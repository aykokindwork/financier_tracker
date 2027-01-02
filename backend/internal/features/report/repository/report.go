package repository

import (
	"context"
	"time"

	"gorm.io/gorm"

	"github.com/aykokindwork/financier_tracker/internal/features/report/model"
)

type ReportRepository struct {
	db *gorm.DB
}

func NewReportRepository(db *gorm.DB) *ReportRepository {
	return &ReportRepository{
		db: db,
	}
}

func (r *ReportRepository) ByCategory(
	ctx context.Context,
	userID int64,
	f model.ReportFilter,
) ([]model.CategoryTotal, error) {
	q := r.db.WithContext(ctx).Table("transactions AS t").
		Select("t.category_id, c.name AS category, t.kind, a.currency, SUM(t.amount)::bigint AS total, COUNT(*) AS count").
		Joins("JOIN accounts a ON a.id = t.account_id").
		Joins("JOIN categories c ON c.id = t.category_id").
		Where("t.user_id = ? AND t.deleted_at IS NULL AND t.transfer_account_id IS NULL", userID)
	if f.From != nil {
		q = q.Where("t.occurred_at >= ?", *f.From)
	}

	if f.To != nil {
		q = q.Where("t.occurred_at <= ?", *f.To)
	}

	var out []model.CategoryTotal
	err := q.Group("t.category_id, c.name, t.kind, a.currency").
		Order("a.currency, t.kind, total DESC, t.category_id").
		Scan(&out).Error
	return out, err
}

func (r *ReportRepository) Monthly(
	ctx context.Context,
	userID int64,
	month time.Time,
) ([]model.CategoryTotal, error) {
	var out []model.CategoryTotal
	err := r.db.WithContext(ctx).Table("monthly_totals AS m").
		Select("m.category_id, c.name AS category, c.kind, m.currency, m.total, m.count").
		Joins("JOIN categories c ON c.id = m.category_id").
		Where("m.user_id = ? AND m.month = ?", userID, month.Format("2006-01-02")).
		Order("m.currency, c.kind, m.total DESC, m.category_id").
		Scan(&out).Error
	return out, err
}

// ByDay суммирует операции по дням UTC, категориям и валютам. from включительно, to нет.
func (r *ReportRepository) ByDay(ctx context.Context, userID int64, from, to time.Time) ([]model.DayTotal, error) {
	var out []model.DayTotal
	err := r.db.WithContext(ctx).Table("transactions AS t").
		Select("(t.occurred_at AT TIME ZONE 'UTC')::date AS day, t.category_id, c.name AS category, "+
			"t.kind, a.currency, SUM(t.amount)::bigint AS total, COUNT(*) AS count").
		Joins("JOIN accounts a ON a.id = t.account_id").
		Joins("JOIN categories c ON c.id = t.category_id").
		Where("t.user_id = ? AND t.deleted_at IS NULL AND t.transfer_account_id IS NULL AND t.occurred_at >= ? AND t.occurred_at < ?", userID, from, to).
		Group("1, t.category_id, c.name, t.kind, a.currency").
		Scan(&out).Error
	return out, err
}
