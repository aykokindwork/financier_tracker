package repository

import (
	"context"
	"slices"
	"strings"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/aykokindwork/financier_tracker/internal/features/category/model"
	"github.com/aykokindwork/financier_tracker/internal/platform/storage/storerr"
)

type CategoryRepository struct{ db *gorm.DB }

func NewCategoryRepository(db *gorm.DB) *CategoryRepository {
	return &CategoryRepository{db: db}
}

func (r *CategoryRepository) Create(ctx context.Context, c *model.Category) error {
	return storerr.Create(r.db.WithContext(ctx).Create(c).Error)
}

func (r *CategoryRepository) ListByUserID(ctx context.Context, userID int64) ([]model.Category, error) {
	var out []model.Category
	err := r.db.WithContext(ctx).Where("user_id = ?", userID).Order("id").Find(&out).Error
	return out, err
}

func (r *CategoryRepository) GetByID(ctx context.Context, userID, id int64) (model.Category, error) {
	var c model.Category
	err := r.db.WithContext(ctx).Where("id = ? AND user_id = ?", id, userID).First(&c).Error
	return c, storerr.Find(err)
}

// Ensure создаёт недостающие категории и возвращает все запрошенные по именам.
// Одновременные вызовы не мешают друг другу: уже существующую категорию вставка пропускает.
func (r *CategoryRepository) Ensure(
	ctx context.Context,
	userID int64,
	want []model.Category,
) (map[string]model.Category, error) {
	// Одинаковый порядок имён: иначе две вставки могут ждать друг друга и упасть с deadlock.
	want = slices.SortedFunc(slices.Values(want), func(a, b model.Category) int {
		return strings.Compare(a.Name, b.Name)
	})

	rows := make([]model.Category, len(want))
	names := make([]string, len(want))
	for i, c := range want {
		rows[i] = model.Category{UserID: userID, Name: c.Name, Kind: c.Kind}
		names[i] = c.Name
	}

	err := r.db.WithContext(ctx).Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "user_id"}, {Name: "name"}},
		DoNothing: true,
	}).Create(&rows).Error
	if err != nil {
		return nil, err
	}

	// Читаем заново: id пропущенных строк вставка не возвращает.
	var found []model.Category
	err = r.db.WithContext(ctx).Where("user_id = ? AND name IN ?", userID, names).Find(&found).Error
	if err != nil {
		return nil, err
	}

	out := make(map[string]model.Category, len(found))
	for _, c := range found {
		out[c.Name] = c
	}

	return out, nil
}
