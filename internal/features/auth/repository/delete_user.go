package repository

import (
	"context"

	"gorm.io/gorm"

	"github.com/aykokindwork/financier_tracker/internal/features/auth/model"
	"github.com/aykokindwork/financier_tracker/internal/platform/app/apperr"
)

// deleteUserData идёт от зависимых таблиц к главным. Сессии и предупреждения о бюджете удалит сама база.
// Новая таблица с данными пользователя должна попасть сюда, за этим следит TestDeleteAccountDB_NothingLeft.
var deleteUserData = []string{
	"DELETE FROM category_rules WHERE user_id = ?",
	"DELETE FROM budgets WHERE category_id IN (SELECT id FROM categories WHERE user_id = ?)",
	"DELETE FROM duplicate_ignores WHERE user_id = ?",
	"DELETE FROM transactions WHERE user_id = ?",
	"DELETE FROM accounts WHERE user_id = ?",
	"DELETE FROM categories WHERE user_id = ?",
	"DELETE FROM monthly_totals WHERE user_id = ?",
	"DELETE FROM outbox_events WHERE user_id = ?", // после операций: их правка могла добавить событие
	"DELETE FROM password_resets WHERE email = (SELECT email FROM users WHERE id = ?)",
	"DELETE FROM users WHERE id = ?",
}

// DeleteUser удаляет пользователя и все его данные насовсем.
// u.PasswordHash это проверенный хеш: если пароль успели сменить, вернётся ErrWrongPassword.
//
// Порядок блокировок один для всех: пользователь, потом его счета и категории. Кто пишет операции,
// тоже начинает с пользователя (holdUser), иначе удаление и запись ждали бы друг друга (deadlock).
//
// Сессии закрываем заранее, отдельной транзакцией. Postgres пропускает FOR KEY SHARE мимо ожидающего
// FOR UPDATE, и непрерывный поток запросов не дал бы удалить аккаунт никогда. Без сессии новые запросы
// получают 401. Если само удаление потом не удастся, нужно будет войти заново и повторить.
func (r *UserRepository) DeleteUser(ctx context.Context, u model.User) error {
	err := r.db.WithContext(ctx).Exec(`DELETE FROM sessions s USING users u
		WHERE s.user_id = u.id AND u.id = ? AND u.password_hash = ?`, u.ID, u.PasswordHash).Error
	if err != nil {
		return err
	}

	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		// Ждём запросы, которые уже пишут данные этого пользователя, и не пускаем новые.
		res := tx.Exec("SELECT 1 FROM users WHERE id = ? AND password_hash = ? FOR UPDATE", u.ID, u.PasswordHash)
		if res.Error != nil {
			return res.Error
		}

		if res.RowsAffected == 0 {
			return apperr.ErrWrongPassword
		}

		// Лимит записывают, держа только категорию, поэтому ждём и таких.
		for _, table := range []string{"accounts", "categories"} {
			if err := tx.Exec("SELECT 1 FROM "+table+" WHERE user_id = ? FOR UPDATE", u.ID).Error; err != nil {
				return err
			}
		}

		for _, q := range deleteUserData {
			if err := tx.Exec(q, u.ID).Error; err != nil {
				return err
			}
		}

		return nil
	})
}
