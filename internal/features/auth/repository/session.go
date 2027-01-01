package repository

import (
	"context"
	"time"

	"gorm.io/gorm"

	"github.com/aykokindwork/financier_tracker/internal/features/auth/model"
	"github.com/aykokindwork/financier_tracker/internal/platform/app/apperr"
)

// CreateSession открывает сессию, только если пароль не сменили, пока его проверяли: иначе вход
// по старому паролю пережил бы смену. FOR SHARE ждёт того, кто меняет пароль прямо сейчас.
func (r *UserRepository) CreateSession(ctx context.Context, u model.User, expiresAt time.Time) (string, error) {
	var id string
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		res := tx.Raw(`INSERT INTO sessions (user_id, expires_at)
			SELECT id, ? FROM users WHERE id = ? AND password_hash = ?
			FOR SHARE
			RETURNING id`, expiresAt, u.ID, u.PasswordHash).Scan(&id)
		if res.Error != nil {
			return res.Error
		}

		if id == "" {
			return apperr.ErrInvalidCredentials
		}

		// Заодно убираем истёкшие. После INSERT: тот же порядок блокировок, что в ChangePassword.
		return tx.Exec("DELETE FROM sessions WHERE user_id = ? AND expires_at < now()", u.ID).Error
	})
	return id, err
}

// SessionExists: срок не смотрим, он есть в самом токене.
func (r *UserRepository) SessionExists(ctx context.Context, userID int64, id string) (bool, error) {
	var ok bool
	err := r.db.WithContext(ctx).
		Raw("SELECT EXISTS (SELECT 1 FROM sessions WHERE id = ? AND user_id = ?)", id, userID).
		Scan(&ok).Error
	return ok, err
}

func (r *UserRepository) DeleteSession(ctx context.Context, id string) error {
	return r.db.WithContext(ctx).Exec("DELETE FROM sessions WHERE id = ?", id).Error
}

// ChangePassword меняет пароль, закрывает все сессии, кроме keepID, и гасит ссылку для сброса.
// u.PasswordHash это проверенный старый хеш: если его уже сменили, вернётся ErrWrongPassword.
func (r *UserRepository) ChangePassword(ctx context.Context, u model.User, newHash, keepID string) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		res := tx.Exec("UPDATE users SET password_hash = ? WHERE id = ? AND password_hash = ?",
			newHash, u.ID, u.PasswordHash)
		if res.Error != nil {
			return res.Error
		}

		if res.RowsAffected == 0 {
			return apperr.ErrWrongPassword
		}

		if err := tx.Exec("DELETE FROM password_resets WHERE email = ?", u.Email).Error; err != nil {
			return err
		}

		return tx.Exec("DELETE FROM sessions WHERE user_id = ? AND id <> ?", u.ID, keepID).Error
	})
}
