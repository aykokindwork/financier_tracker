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
func (r *UserRepository) CreateSession(ctx context.Context, u model.User, refreshHash []byte, expiresAt time.Time) (string, error) {
	var id string
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		res := tx.Raw(`INSERT INTO sessions (user_id, refresh_hash, expires_at)
			SELECT id, ?, ? FROM users WHERE id = ? AND password_hash = ?
			FOR SHARE
			RETURNING id`, refreshHash, expiresAt, u.ID, u.PasswordHash).Scan(&id)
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

// RotateRefresh заменяет хеш refresh-токена и продлевает сессию. Уже заменённый токен в течение Grace
// ничего не меняет, а позже закрывает сессию и возвращает ErrRefreshReused.
func (r *UserRepository) RotateRefresh(ctx context.Context, rot model.Rotation) (int64, error) {
	var s struct {
		UserID            int64
		Current, Repeated bool
	}
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		// FOR UPDATE: одновременные обновления идут по очереди и видят результат друг друга.
		err := tx.Raw(`SELECT user_id, refresh_hash IS NOT DISTINCT FROM ? AS current,
				COALESCE(prev_refresh_hash = ? AND refreshed_at > now() - make_interval(secs => ?), false) AS repeated
			FROM sessions WHERE id = ? AND expires_at > now() FOR UPDATE`,
			rot.OldHash, rot.OldHash, rot.Grace.Seconds(), rot.SessionID).Scan(&s).Error
		switch {
		case err != nil:
			return err
		case s.UserID == 0:
			return apperr.ErrUnauthorized
		case s.Current:
			return tx.Exec(`UPDATE sessions SET refresh_hash = ?, prev_refresh_hash = ?, refreshed_at = now(), expires_at = ?
				WHERE id = ?`, rot.NewHash, rot.OldHash, rot.ExpiresAt, rot.SessionID).Error
		case s.Repeated:
			return nil
		default:
			return tx.Exec("DELETE FROM sessions WHERE id = ?", rot.SessionID).Error
		}
	})
	if err == nil && !s.Current && !s.Repeated {
		err = apperr.ErrRefreshReused // после транзакции: удаление сессии должно сохраниться
	}

	return s.UserID, err
}

// SessionExists: срок не смотрим, access-токен истекает намного раньше сессии.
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
