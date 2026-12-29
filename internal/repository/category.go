package repository

import (
	"context"

	"github.com/aykokindwork/financier_tracker/internal/model"
	"gorm.io/gorm"
)

type CategoryRepository struct{ db *gorm.DB }

func NewCategoryRepository(db *gorm.DB) *CategoryRepository {
	return &CategoryRepository{db: db}
}

func (r *CategoryRepository) Create(ctx context.Context, c *model.Category) error {
	return mapCreateErr(r.db.WithContext(ctx).Create(c).Error)
}

func (r *CategoryRepository) ListByUserID(ctx context.Context, userID int64) ([]model.Category, error) {
	var out []model.Category
	err := r.db.WithContext(ctx).Where("user_id = ?", userID).Order("id").Find(&out).Error
	return out, err
}

func (r *CategoryRepository) GetByID(ctx context.Context, userID, id int64) (model.Category, error) {
	var c model.Category
	err := r.db.WithContext(ctx).Where("id = ? AND user_id = ?", id, userID).First(&c).Error
	return c, mapFindErr(err)
}
