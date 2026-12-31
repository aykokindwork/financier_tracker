package service

import (
	"context"
	"strings"

	"github.com/aykokindwork/financier_tracker/internal/features/account/model"
	"github.com/aykokindwork/financier_tracker/internal/platform/app/apperr"
)

type AccountRepo interface {
	Create(ctx context.Context, a *model.Account) error
	ListByUserID(ctx context.Context, userID int64) ([]model.Account, error)
	GetByID(ctx context.Context, userID, id int64) (model.Account, error)
}

type AccountService struct{ repo AccountRepo }

func NewAccountService(repo AccountRepo) *AccountService {
	return &AccountService{repo: repo}
}

func (s *AccountService) Create(
	ctx context.Context,
	userID int64,
	name, currency string,
) (model.Account, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return model.Account{}, apperr.ErrInvalidName
	}

	a := model.Account{
		UserID:   userID,
		Name:     name,
		Currency: strings.ToUpper(currency),
	}
	if err := s.repo.Create(ctx, &a); err != nil {
		return model.Account{}, err
	}

	return a, nil
}

func (s *AccountService) List(ctx context.Context, userID int64) ([]model.Account, error) {
	return s.repo.ListByUserID(ctx, userID)
}

func (s *AccountService) Get(ctx context.Context, userID, id int64) (model.Account, error) {
	return s.repo.GetByID(ctx, userID, id)
}
