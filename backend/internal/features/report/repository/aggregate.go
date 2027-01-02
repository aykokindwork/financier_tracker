package repository

import (
	"context"

	"github.com/aykokindwork/financier_tracker/internal/features/report/model"
	"github.com/aykokindwork/financier_tracker/internal/platform/app/apperr"
	"github.com/aykokindwork/financier_tracker/internal/platform/storage/storerr"
	"gorm.io/gorm"
)

type AggregateRepository struct{ db *gorm.DB }

func NewAggregateRepository(db *gorm.DB) *AggregateRepository {
	return &AggregateRepository{db: db}
}

// Apply применяет поправки события ровно один раз: номер события и суммы пишутся в одной транзакции.
// Порядок событий не важен: вычесть можно и раньше, чем придёт создание.
// Аккаунт удалён: событие опоздало, считать нечего. Это не ошибка, в DLQ ему не нужно.
func (r *AggregateRepository) Apply(ctx context.Context, eventID int64, deltas []model.TotalDelta) error {
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		// Блокировка не даёт удалить аккаунт посередине: иначе суммы записались бы уже после его удаления.
		user := tx.Exec("SELECT 1 FROM users WHERE id = ? FOR KEY SHARE", deltas[0].UserID)
		if user.Error != nil || user.RowsAffected == 0 {
			return user.Error
		}

		res := tx.Exec("INSERT INTO processed_events (event_id) VALUES (?) ON CONFLICT DO NOTHING", eventID)
		if res.Error != nil || res.RowsAffected == 0 {
			return res.Error
		}

		for _, d := range deltas {
			res := tx.Exec(`INSERT INTO monthly_totals (user_id, month, category_id, currency, total, count)
				SELECT ?, date_trunc('month', ?::timestamptz AT TIME ZONE 'UTC')::date, ?, currency, ?, ?
				FROM accounts WHERE id = ?
				ON CONFLICT (user_id, month, category_id, currency) DO UPDATE
				SET total = monthly_totals.total + EXCLUDED.total, count = monthly_totals.count + EXCLUDED.count`,
				d.UserID, d.OccurredAt, d.CategoryID, d.Amount, d.Count, d.AccountID)
			if res.Error != nil {
				return res.Error
			}

			// Ничего не вставилось: счёта нет. Ошибка отменит и запись в processed_events,
			// иначе событие считалось бы учтённым, а суммы бы не было.
			if res.RowsAffected == 0 {
				return apperr.ErrAccountNotFound
			}

			// Операций не осталось: пустая строка попала бы в отчёт и в сверку.
			err := tx.Exec(`DELETE FROM monthly_totals
				WHERE user_id = ? AND category_id = ? AND total = 0 AND count = 0`, d.UserID, d.CategoryID).Error
			if err != nil {
				return err
			}
		}

		return nil
	})
	return storerr.Postgres(err)
}
