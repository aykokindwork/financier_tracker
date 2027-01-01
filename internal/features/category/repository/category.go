package repository

import (
	"context"
	"slices"
	"strings"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/aykokindwork/financier_tracker/internal/features/category/model"
	"github.com/aykokindwork/financier_tracker/internal/platform/app/apperr"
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
		Columns:     []clause.Column{{Name: "user_id"}, {Name: "name"}},
		TargetWhere: clause.Where{Exprs: []clause.Expression{clause.Expr{SQL: "deleted_at IS NULL"}}},
		DoNothing:   true,
	}).Create(&rows).Error
	if err != nil {
		return nil, storerr.Create(err)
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

func (r *CategoryRepository) Rename(ctx context.Context, userID, id int64, name string) error {
	res := r.db.WithContext(ctx).Model(&model.Category{}).Where("id = ? AND user_id = ?", id, userID).Update("name", name)
	if res.Error == nil && res.RowsAffected == 0 {
		return apperr.ErrNotFound
	}

	return storerr.Create(res.Error)
}

// Delete помечает категорию удалённой и стирает её правила и лимит. Если есть операции, ничего не меняет.
// FOR UPDATE ждёт тех, кто прямо сейчас пишет операцию, и не пускает новых: см. holdRefs.
func (r *CategoryRepository) Delete(ctx context.Context, userID, id int64) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var c model.Category
		err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("id = ? AND user_id = ?", id, userID).First(&c).Error
		if err != nil {
			return storerr.Find(err)
		}

		var used bool
		err = tx.Raw(`SELECT EXISTS (SELECT 1 FROM transactions
			WHERE category_id = ? AND deleted_at IS NULL)`, id).Scan(&used).Error
		if err != nil {
			return err
		}

		if used {
			return apperr.ErrCategoryInUse
		}

		if err := tx.Exec("DELETE FROM category_rules WHERE category_id = ?", id).Error; err != nil {
			return err
		}

		if err := tx.Exec("DELETE FROM budgets WHERE category_id = ?", id).Error; err != nil {
			return err
		}

		return tx.Delete(&c).Error
	})
}
