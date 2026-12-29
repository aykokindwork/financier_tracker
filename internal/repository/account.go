package repository

import (
	"context"

	"github.com/aykokindwork/financier_tracker/internal/model"
	"gorm.io/gorm"
)

type AccountRepository struct{ db *gorm.DB }

func NewAccountRepository(db *gorm.DB) *AccountRepository {
	return &AccountRepository{db: db}
}

func (r *AccountRepository) Create(ctx context.Context, a *model.Account) error {
	return mapCreateErr(r.db.WithContext(ctx).Create(a).Error)
}

func (r *AccountRepository) ListByUserID(ctx context.Context, userID int64) ([]model.Account, error) {
	var out []model.Account
	err := r.db.WithContext(ctx).Where("user_id = ?", userID).Order("id").Find(&out).Error
	return out, err
}

// Ownership: фильтр по user_id прямо в запросе. Чужой id = ErrNotFound.
func (r *AccountRepository) GetByID(ctx context.Context, userID, id int64) (model.Account, error) {
	var a model.Account
	err := r.db.WithContext(ctx).Where("id = ? AND user_id = ?", id, userID).First(&a).Error
	return a, mapFindErr(err)
}
