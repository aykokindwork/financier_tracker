package service

import (
	"context"
	"errors"
	"time"

	"github.com/aykokindwork/financier_tracker/internal/apperr"
	"github.com/aykokindwork/financier_tracker/internal/model"
)

const (
	defaultLimit = 50
	maxLimit     = 200
)

type TransactionRepo interface {
	Create(ctx context.Context, t *model.Transaction) error
	GetByID(ctx context.Context, userID, id int64) (model.Transaction, error)
	List(ctx context.Context, userID int64, f model.TransactionFilter) ([]model.Transaction, error)
}

type AccountReader interface {
	GetByID(ctx context.Context, userID, id int64) (model.Account, error)
}

type CategoryReader interface {
	GetByID(ctx context.Context, userID, id int64) (model.Category, error)
}

type TransactionService struct {
	repo       TransactionRepo
	accounts   AccountReader
	categories CategoryReader
}

func NewTransactionService(repo TransactionRepo, accounts AccountReader, categories CategoryReader) *TransactionService {
	return &TransactionService{repo: repo, accounts: accounts, categories: categories}
}

func (s *TransactionService) Create(ctx context.Context, userID int64, t model.Transaction) (model.Transaction, error) {
	if t.Amount <= 0 {
		return model.Transaction{}, apperr.ErrInvalidAmount
	}
	if _, err := s.accounts.GetByID(ctx, userID, t.AccountID); err != nil {
		if errors.Is(err, apperr.ErrNotFound) {
			return model.Transaction{}, apperr.ErrAccountNotFound
		}
		return model.Transaction{}, err
	}
	cat, err := s.categories.GetByID(ctx, userID, t.CategoryID)
	if err != nil {
		if errors.Is(err, apperr.ErrNotFound) {
			return model.Transaction{}, apperr.ErrCategoryNotFound
		}
		return model.Transaction{}, err
	}

	t.UserID = userID
	t.Kind = cat.Kind
	if t.OccurredAt.IsZero() {
		t.OccurredAt = time.Now()
	}
	t.OccurredAt = t.OccurredAt.UTC()

	if err := s.repo.Create(ctx, &t); err != nil {
		return model.Transaction{}, err
	}
	return t, nil
}

func (s *TransactionService) Get(ctx context.Context, userID, id int64) (model.Transaction, error) {
	return s.repo.GetByID(ctx, userID, id)
}

func (s *TransactionService) List(ctx context.Context, userID int64, f model.TransactionFilter) ([]model.Transaction, error) {
	if f.Limit <= 0 {
		f.Limit = defaultLimit
	}
	if f.Limit > maxLimit {
		f.Limit = maxLimit
	}
	return s.repo.List(ctx, userID, f)
}
