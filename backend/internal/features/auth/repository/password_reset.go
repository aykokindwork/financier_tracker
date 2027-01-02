package repository

import (
	"context"
	"time"

	"gorm.io/gorm"

	"github.com/aykokindwork/financier_tracker/internal/platform/app/apperr"
)

// RequestReset ставит письмо в очередь. Есть ли такой аккаунт, здесь не проверяем: см. миграцию.
func (r *UserRepository) RequestReset(ctx context.Context, email string) error {
	return r.db.WithContext(ctx).Exec(`INSERT INTO password_resets (email) VALUES (?)
		ON CONFLICT (email) DO UPDATE SET requested_at = now(), send_after = now()`, email).Error
}

// CleanResets удаляет запросы, которые больше не нужны: аккаунта нет, код истёк
// или письмо не удалось отправить за giveUp.
func (r *UserRepository) CleanResets(ctx context.Context, giveUp time.Duration) error {
	return r.db.WithContext(ctx).Exec(`DELETE FROM password_resets r
		WHERE r.send_after <= now() AND (r.requested_at < now() - make_interval(secs => ?)
			OR NOT EXISTS (SELECT 1 FROM users u WHERE u.email = r.email))
		OR r.send_after IS NULL AND r.expires_at < now()`, giveUp.Seconds()).Error
}

// TakeReset берёт следующий запрос из очереди и записывает ему новый код, старый перестаёт действовать.
// Если отправить не получится, запрос вернётся в очередь через retry. Пустая почта: очередь пуста.
func (r *UserRepository) TakeReset(ctx context.Context, tokenHash []byte, ttl, retry time.Duration) (string, error) {
	var email string
	err := r.db.WithContext(ctx).Raw(`UPDATE password_resets SET token_hash = ?,
			expires_at = now() + make_interval(secs => ?), send_after = now() + make_interval(secs => ?)
		WHERE email = (SELECT r.email FROM password_resets r JOIN users u ON u.email = r.email
			WHERE r.send_after <= now() ORDER BY r.send_after LIMIT 1 FOR UPDATE OF r SKIP LOCKED)
		RETURNING email`, tokenHash, ttl.Seconds(), retry.Seconds()).Scan(&email).Error
	return email, err
}

// ResetSent: письмо ушло, повторять не нужно.
func (r *UserRepository) ResetSent(ctx context.Context, tokenHash []byte) error {
	return r.db.WithContext(ctx).Exec("UPDATE password_resets SET send_after = NULL WHERE token_hash = ?", tokenHash).Error
}

func (r *UserRepository) DropReset(ctx context.Context, tokenHash []byte) error {
	return r.db.WithContext(ctx).Exec("DELETE FROM password_resets WHERE token_hash = ?", tokenHash).Error
}

// FindReset возвращает почту, которой выдан действующий код.
func (r *UserRepository) FindReset(ctx context.Context, tokenHash []byte) (string, error) {
	var email string
	err := r.db.WithContext(ctx).
		Raw("SELECT email FROM password_resets WHERE token_hash = ? AND expires_at > now()", tokenHash).
		Scan(&email).Error
	if err == nil && email == "" {
		return "", apperr.ErrResetInvalid
	}

	return email, err
}

// ResetPassword меняет пароль по коду, гасит код и закрывает все сессии.
// Порядок блокировок общий: сначала пользователь, потом остальное.
func (r *UserRepository) ResetPassword(ctx context.Context, tokenHash []byte, newHash string) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var userID int64
		err := tx.Raw(`UPDATE users u SET password_hash = ? FROM password_resets r
			WHERE r.token_hash = ? AND r.expires_at > now() AND u.email = r.email
			RETURNING u.id`, newHash, tokenHash).Scan(&userID).Error
		if err != nil {
			return err
		}

		// Код удаляет только первый из одновременных запросов. Остальные его не найдут,
		// и их пароль откатится.
		used := tx.Exec("DELETE FROM password_resets WHERE token_hash = ?", tokenHash)
		if used.Error != nil {
			return used.Error
		}

		if userID == 0 || used.RowsAffected == 0 {
			return apperr.ErrResetInvalid
		}

		return tx.Exec("DELETE FROM sessions WHERE user_id = ?", userID).Error
	})
}
