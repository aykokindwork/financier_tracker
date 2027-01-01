package repository

import (
	"context"
	"time"

	"gorm.io/gorm"

	"github.com/aykokindwork/financier_tracker/internal/features/budget/model"
	"github.com/aykokindwork/financier_tracker/internal/platform/app/apperr"
)

type BudgetRepository struct{ db *gorm.DB }

func NewBudgetRepository(db *gorm.DB) *BudgetRepository {
	return &BudgetRepository{db: db}
}

// Set создаёт лимит или заменяет прежний. Если он изменился, предупреждение за month стирается:
// оно было о старом лимите. FOR KEY SHARE не даёт удалить категорию, пока пишем лимит.
func (r *BudgetRepository) Set(ctx context.Context, userID int64, b model.Budget, month time.Time) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		res := tx.Exec(`INSERT INTO budgets (category_id, currency, amount)
			SELECT id, ?, ? FROM categories WHERE id = ? AND user_id = ? AND deleted_at IS NULL FOR KEY SHARE
			ON CONFLICT (category_id) DO UPDATE SET currency = EXCLUDED.currency, amount = EXCLUDED.amount`,
			b.Currency, b.Amount, b.CategoryID, userID)
		if res.Error != nil {
			return res.Error
		}

		if res.RowsAffected == 0 {
			return apperr.ErrNotFound
		}

		return tx.Exec(`DELETE FROM budget_alerts
			WHERE category_id = ? AND month = ? AND (limit_amount <> ? OR currency <> ?)`,
			b.CategoryID, month, b.Amount, b.Currency).Error
	})
}

func (r *BudgetRepository) Delete(ctx context.Context, userID, categoryID int64) error {
	res := r.db.WithContext(ctx).Exec(`DELETE FROM budgets b USING categories c
		WHERE b.category_id = ? AND c.id = b.category_id AND c.user_id = ?`, categoryID, userID)
	if res.Error == nil && res.RowsAffected == 0 {
		return apperr.ErrNotFound
	}

	return res.Error
}

// Statuses считает расходы с from включительно до to. Покупки в другой валюте и переводы не входят.
// Сначала суммы за месяц по индексу (user_id, occurred_at), потом к ним присоединяются лимиты.
func (r *BudgetRepository) Statuses(ctx context.Context, userID int64, from, to time.Time) ([]model.Status, error) {
	var out []model.Status
	err := r.db.WithContext(ctx).Raw(`SELECT b.category_id, b.currency, b.amount, c.name AS category,
			COALESCE(s.spent, 0) AS spent
		FROM budgets b
		JOIN categories c ON c.id = b.category_id
		LEFT JOIN (
			SELECT t.category_id, a.currency, SUM(t.amount)::bigint AS spent
			FROM transactions t JOIN accounts a ON a.id = t.account_id
			WHERE t.user_id = ? AND t.occurred_at >= ? AND t.occurred_at < ?
			  AND t.deleted_at IS NULL AND t.transfer_account_id IS NULL
			GROUP BY 1, 2
		) s ON s.category_id = b.category_id AND s.currency = b.currency
		WHERE c.user_id = ?
		ORDER BY c.name`, userID, from, to, userID).Scan(&out).Error
	return out, err
}
