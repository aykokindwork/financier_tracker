package repository

import (
	"context"

	"github.com/aykokindwork/financier_tracker/internal/model"
	"gorm.io/gorm"
)

type AggregateRepository struct{ db *gorm.DB }

func NewAggregateRepository(db *gorm.DB) *AggregateRepository {
	return &AggregateRepository{db: db}
}

func (r *AggregateRepository) Apply(ctx context.Context, eventID int64, ev model.TransactionCreated) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		res := tx.Exec("INSERT INTO processed_events (event_id) VALUES (?) ON CONFLICT DO NOTHING", eventID)
		if res.Error != nil || res.RowsAffected == 0 {
			return res.Error
		}

		return tx.Exec(`INSERT INTO monthly_totals (user_id, month, category_id, currency, total, count)
			SELECT ?, date_trunc('month', ?::timestamptz AT TIME ZONE 'UTC')::date, ?, currency, ?, 1
			FROM accounts WHERE id = ?
			ON CONFLICT (user_id, month, category_id, currency) DO UPDATE
			SET total = monthly_totals.total + EXCLUDED.total, count = monthly_totals.count + 1`,
			ev.UserID, ev.OccurredAt, ev.CategoryID, ev.Amount, ev.AccountID).Error
	})
}
