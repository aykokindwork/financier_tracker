package service

import (
	"context"
	"strings"

	"github.com/aykokindwork/financier_tracker/internal/features/category/model"
	"github.com/aykokindwork/financier_tracker/internal/platform/app/apperr"
)

type CategoryRepo interface {
	Create(ctx context.Context, c *model.Category) error
	Rename(ctx context.Context, userID, id int64, name string) error
	Delete(ctx context.Context, userID, id int64) error
	GetByID(ctx context.Context, userID, id int64) (model.Category, error)
	ListByUserID(ctx context.Context, userID int64) ([]model.Category, error)
}

type CategoryService struct{ repo CategoryRepo }

func NewCategoryService(repo CategoryRepo) *CategoryService {
	return &CategoryService{repo: repo}
}

func (s *CategoryService) Create(
	ctx context.Context,
	userID int64,
	name, kind string,
) (model.Category, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return model.Category{}, apperr.ErrInvalidName
	}

	c := model.Category{
		UserID: userID,
		Name:   name,
		Kind:   kind,
	}
	if err := s.repo.Create(ctx, &c); err != nil {
		return model.Category{}, err
	}

	return c, nil
}

func (s *CategoryService) List(ctx context.Context, userID int64) ([]model.Category, error) {
	return s.repo.ListByUserID(ctx, userID)
}

func (s *CategoryService) Rename(ctx context.Context, userID, id int64, name string) (model.Category, error) {
	if err := s.repo.Rename(ctx, userID, id, name); err != nil {
		return model.Category{}, err
	}

	return s.repo.GetByID(ctx, userID, id)
}

func (s *CategoryService) Delete(ctx context.Context, userID, id int64) error {
	return s.repo.Delete(ctx, userID, id)
}
