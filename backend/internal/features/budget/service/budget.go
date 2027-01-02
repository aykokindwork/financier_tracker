package service

import (
	"context"
	"time"

	"github.com/aykokindwork/financier_tracker/internal/features/budget/model"
	categorymodel "github.com/aykokindwork/financier_tracker/internal/features/category/model"
	"github.com/aykokindwork/financier_tracker/internal/platform/app/apperr"
)

type BudgetRepo interface {
	Set(ctx context.Context, userID int64, b model.Budget, month time.Time) error
	Delete(ctx context.Context, userID, categoryID int64) error
	Statuses(ctx context.Context, userID int64, from, to time.Time) ([]model.Status, error)
}

type CategoryReader interface {
	GetByID(ctx context.Context, userID, id int64) (categorymodel.Category, error)
}

type BudgetService struct {
	repo       BudgetRepo
	categories CategoryReader
}

func NewBudgetService(repo BudgetRepo, categories CategoryReader) *BudgetService {
	return &BudgetService{repo: repo, categories: categories}
}

// Set задаёт лимит. Он бывает только у категории расходов.
func (s *BudgetService) Set(ctx context.Context, userID int64, b model.Budget) error {
	if b.Amount <= 0 {
		return apperr.ErrInvalidAmount
	}

	cat, err := s.categories.GetByID(ctx, userID, b.CategoryID)
	if err != nil {
		return err
	}

	if cat.Kind != categorymodel.CategoryKindExpense {
		return apperr.ErrBudgetKind
	}

	return s.repo.Set(ctx, userID, b, model.MonthOf(time.Now()))
}

func (s *BudgetService) Delete(ctx context.Context, userID, categoryID int64) error {
	return s.repo.Delete(ctx, userID, categoryID)
}

// List возвращает лимиты и расходы за месяц. month это его первый день по UTC, как в месячном отчёте.
func (s *BudgetService) List(ctx context.Context, userID int64, month time.Time) ([]model.Status, error) {
	return s.repo.Statuses(ctx, userID, month, month.AddDate(0, 1, 0))
}
