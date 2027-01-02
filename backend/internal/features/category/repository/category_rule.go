package repository

import (
	"context"

	"gorm.io/gorm"

	"github.com/aykokindwork/financier_tracker/internal/features/category/model"
)

type CategoryRuleRepository struct{ db *gorm.DB }

func NewCategoryRuleRepository(db *gorm.DB) *CategoryRuleRepository {
	return &CategoryRuleRepository{db: db}
}

// ListByUserID возвращает правила пользователя.
func (r *CategoryRuleRepository) ListByUserID(
	ctx context.Context,
	userID int64,
) (map[model.RuleKey]model.Category, error) {
	var rows []struct {
		MerchantKey string
		model.Category
	}
	err := r.db.WithContext(ctx).Raw(`SELECT r.merchant_key, c.*
		FROM category_rules r JOIN categories c ON c.id = r.category_id AND c.user_id = r.user_id AND c.kind = r.kind
		WHERE r.user_id = ?`, userID).Scan(&rows).Error
	if err != nil {
		return nil, err
	}

	out := make(map[model.RuleKey]model.Category, len(rows))
	for _, row := range rows {
		out[model.RuleKey{MerchantKey: row.MerchantKey, Kind: row.Kind}] = row.Category
	}

	return out, nil
}
