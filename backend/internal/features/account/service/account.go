package service

import (
	"context"
	"strings"
	"time"

	"github.com/aykokindwork/financier_tracker/internal/features/account/model"
	"github.com/aykokindwork/financier_tracker/internal/platform/app/apperr"
)

type AccountRepo interface {
	Create(ctx context.Context, a *model.Account) error
	Rename(ctx context.Context, userID, id int64, name string) error
	Delete(ctx context.Context, userID, id int64) error
	ListBalances(ctx context.Context, userID int64, until time.Time) ([]model.AccountBalance, error)
	GetBalance(ctx context.Context, userID, id int64, until time.Time) (model.AccountBalance, error)
	SetOpening(ctx context.Context, userID, id, amount int64, date time.Time) error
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

func (s *AccountService) List(ctx context.Context, userID int64) ([]model.AccountBalance, error) {
	return s.repo.ListBalances(ctx, userID, tomorrow())
}

func (s *AccountService) Get(ctx context.Context, userID, id int64) (model.AccountBalance, error) {
	return s.repo.GetBalance(ctx, userID, id, tomorrow())
}

// SetOpening задаёт точку отсчёта: в конце дня date на счёте было amount. Операции по этот день
// включительно уже учтены в amount, баланс меняют только более поздние.
func (s *AccountService) SetOpening(
	ctx context.Context,
	userID, id, amount int64,
	date time.Time,
) (model.AccountBalance, error) {
	// День должен закончиться: покупки, сделанные сегодня после ввода, иначе не попали бы в баланс.
	if !date.Before(tomorrow().AddDate(0, 0, -1)) {
		return model.AccountBalance{}, apperr.ErrOpeningDate
	}

	if err := s.repo.SetOpening(ctx, userID, id, amount, date); err != nil {
		return model.AccountBalance{}, err
	}

	return s.Get(ctx, userID, id)
}

// tomorrow это начало завтрашнего дня UTC. Операции с будущей датой на баланс пока не влияют.
func tomorrow() time.Time {
	return time.Now().UTC().Truncate(24*time.Hour).AddDate(0, 0, 1)
}

func (s *AccountService) Rename(ctx context.Context, userID, id int64, name string) (model.AccountBalance, error) {
	if err := s.repo.Rename(ctx, userID, id, name); err != nil {
		return model.AccountBalance{}, err
	}

	return s.Get(ctx, userID, id)
}

func (s *AccountService) Delete(ctx context.Context, userID, id int64) error {
	return s.repo.Delete(ctx, userID, id)
}
