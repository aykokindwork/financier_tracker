package repository

import (
	"context"

	"github.com/aykokindwork/financier_tracker/internal/model"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type TransactionRepository struct{ db *gorm.DB }

func NewTransactionRepository(db *gorm.DB) *TransactionRepository {
	return &TransactionRepository{db: db}
}

func (r *TransactionRepository) CreateIdempotent(ctx context.Context, t *model.Transaction) (model.Transaction, bool, error) {
	res := r.db.WithContext(ctx).
		Clauses(clause.OnConflict{
			Columns: []clause.Column{
				{Name: "user_id"},
				{Name: "idempotency_key"},
			},
			DoNothing: true,
		}).
		Create(t)
	if res.Error != nil {
		return model.Transaction{}, false, res.Error
	}
	if res.RowsAffected == 1 {
		return *t, true, nil
	}

	var existing model.Transaction
	err := r.db.WithContext(ctx).
		Where("user_id = ? AND idempotency_key = ?", t.UserID, *t.IdempotencyKey).
		First(&existing).Error
	return existing, false, mapFindErr(err)
}

func (r *TransactionRepository) GetByID(ctx context.Context, userID, id int64) (model.Transaction, error) {
	var t model.Transaction
	err := r.db.WithContext(ctx).Where("id = ? AND user_id = ?", id, userID).First(&t).Error
	return t, mapFindErr(err)
}

func (r *TransactionRepository) List(ctx context.Context, userID int64, f model.TransactionFilter) ([]model.Transaction, error) {
	q := r.db.WithContext(ctx).Where("user_id = ?", userID)
	if f.AccountID != nil {
		q = q.Where("account_id = ?", *f.AccountID)
	}
	if f.CategoryID != nil {
		q = q.Where("category_id = ?", *f.CategoryID)
	}
	if f.From != nil {
		q = q.Where("occurred_at >= ?", *f.From)
	}
	if f.To != nil {
		q = q.Where("occurred_at <= ?", *f.To)
	}
	var out []model.Transaction
	err := q.Order("occurred_at DESC, id DESC").Limit(f.Limit).Offset(f.Offset).Find(&out).Error
	return out, err
}
