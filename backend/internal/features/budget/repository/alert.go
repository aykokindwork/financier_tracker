package repository

import (
	"context"
	"time"

	"gorm.io/gorm"

	"github.com/aykokindwork/financier_tracker/internal/features/budget/model"
	"github.com/aykokindwork/financier_tracker/internal/platform/storage/storerr"
)

type AlertRepository struct{ db *gorm.DB }

func NewAlertRepository(db *gorm.DB) *AlertRepository {
	return &AlertRepository{db: db}
}

// AlertIfExceeded считает расходы категории за месяц и, если лимит превышен, записывает предупреждение.
// Лимита нет, он не превышен или предупреждение уже есть: ничего не делает.
// FOR SHARE ждёт тех, кто прямо сейчас меняет лимит: иначе предупреждение было бы о старом.
func (r *AlertRepository) AlertIfExceeded(ctx context.Context, userID, categoryID int64, month time.Time) (bool, error) {
	res := r.db.WithContext(ctx).Exec(`INSERT INTO budget_alerts (category_id, month, currency, limit_amount, spent)
		SELECT b.category_id, ?, b.currency, b.amount, s.spent
		FROM budgets b CROSS JOIN LATERAL (
			SELECT COALESCE(SUM(t.amount), 0)::bigint AS spent
			FROM transactions t JOIN accounts a ON a.id = t.account_id
			WHERE t.user_id = ? AND t.category_id = b.category_id AND a.currency = b.currency
			  AND t.occurred_at >= ? AND t.occurred_at < ?
			  AND t.deleted_at IS NULL AND t.transfer_account_id IS NULL
		) s
		WHERE b.category_id = ? AND s.spent > b.amount
		FOR SHARE OF b
		ON CONFLICT (category_id, month) DO NOTHING`,
		month, userID, month, month.AddDate(0, 1, 0), categoryID)
	return res.RowsAffected > 0, storerr.Postgres(res.Error)
}

func (r *AlertRepository) ListByUserID(ctx context.Context, userID int64) ([]model.Alert, error) {
	var out []model.Alert
	err := r.db.WithContext(ctx).Raw(`SELECT al.*, c.name AS category
		FROM budget_alerts al JOIN categories c ON c.id = al.category_id
		WHERE c.user_id = ?
		ORDER BY al.month DESC, al.created_at DESC, al.category_id`, userID).Scan(&out).Error
	return out, err
}
