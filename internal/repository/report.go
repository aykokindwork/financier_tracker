package repository

import (
	"context"

	"github.com/aykokindwork/financier_tracker/internal/model"
	"gorm.io/gorm"
)

type ReportRepository struct {
	db *gorm.DB
}

func NewReportRepository(db *gorm.DB) *ReportRepository {
	return &ReportRepository{
		db: db,
	}
}

func (r *ReportRepository) ByCategory(ctx context.Context, userID int64, f model.ReportFilter) ([]model.CategoryTotal, error) {
	q := r.db.WithContext(ctx).Table("transactions AS t").
		Select("t.category_id, c.name AS category, t.kind, a.currency, SUM(t.amount)::bigint AS total, COUNT(*) AS count").
		Joins("JOIN accounts a ON a.id = t.account_id").
		Joins("JOIN categories c ON c.id = t.category_id").
		Where("t.user_id = ?", userID)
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
