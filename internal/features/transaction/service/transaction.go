package service

import (
	"context"
	"errors"
	"time"

	accountmodel "github.com/aykokindwork/financier_tracker/internal/features/account/model"
	categorymodel "github.com/aykokindwork/financier_tracker/internal/features/category/model"
	ratemodel "github.com/aykokindwork/financier_tracker/internal/features/rate/model"
	"github.com/aykokindwork/financier_tracker/internal/features/transaction/model"
	"github.com/aykokindwork/financier_tracker/internal/platform/app/apperr"
)

const (
	maxPageLimit = 200
)

type TransactionRepo interface {
	CreateIdempotent(ctx context.Context, t *model.Transaction) (model.Transaction, bool, error)
	GetByID(ctx context.Context, userID, id int64) (model.Transaction, error)
	List(ctx context.Context, userID int64, f model.TransactionFilter) ([]model.Transaction, error)
	Update(ctx context.Context, userID, id int64, p model.TransactionPatch, remember *categorymodel.RuleKey) (model.Transaction, error)
	Delete(ctx context.Context, userID, id int64) error
	Export(ctx context.Context, userID int64, p model.Period, write func(model.ExportRow) error) error
	HasOtherCurrency(ctx context.Context, userID int64, currency string) (bool, error)
	EachCandidate(ctx context.Context, userID int64, visit func(model.Candidate)) error
	IgnoredPairs(ctx context.Context, userID int64) ([]model.PairIDs, error)
	WithSource(ctx context.Context, userID int64, ids []int64) (map[int64]model.SourcedTransaction, error)
	IgnorePair(ctx context.Context, userID int64, p model.PairIDs) error
}

type AccountReader interface {
	GetByID(ctx context.Context, userID, id int64) (accountmodel.Account, error)
}

type CategoryReader interface {
	GetByID(ctx context.Context, userID, id int64) (categorymodel.Category, error)
	Ensure(ctx context.Context, userID int64, want []categorymodel.Category) (map[string]categorymodel.Category, error)
}

// RateBooks загружает курсы на нужные дни.
type RateBooks interface {
	Load(ctx context.Context, days []time.Time) (ratemodel.Book, error)
}

type TransactionService struct {
	repo       TransactionRepo
	accounts   AccountReader
	categories CategoryReader
	rates      RateBooks
}

func NewTransactionService(
	repo TransactionRepo,
	accounts AccountReader,
	categories CategoryReader,
	rates RateBooks,
) *TransactionService {
	return &TransactionService{
		repo:       repo,
		accounts:   accounts,
		categories: categories,
		rates:      rates,
	}
}

func (s *TransactionService) Create(
	ctx context.Context,
	userID int64,
	key string,
	t model.Transaction,
) (model.Transaction, bool, error) {
	key, err := model.NormalizeKey(key)
	if err != nil {
		return model.Transaction{}, false, err
	}

	if t.Amount <= 0 {
		return model.Transaction{}, false, apperr.ErrInvalidAmount
	}

	hash := model.RequestHash(t)

	if _, err := s.accounts.GetByID(ctx, userID, t.AccountID); err != nil {
		if errors.Is(err, apperr.ErrNotFound) {
			return model.Transaction{}, false, apperr.ErrAccountNotFound
		}

		return model.Transaction{}, false, err
	}

	cat, err := s.categories.GetByID(ctx, userID, t.CategoryID)
	if err != nil {
		if errors.Is(err, apperr.ErrNotFound) {
			return model.Transaction{}, false, apperr.ErrCategoryNotFound
		}

		return model.Transaction{}, false, err
	}

	t.Kind = cat.Kind
	return s.save(ctx, userID, key, hash, t)
}

// save записывает операцию один раз на каждый Idempotency-Key. replayed: такая уже была.
func (s *TransactionService) save(
	ctx context.Context, userID int64, key, hash string, t model.Transaction,
) (stored model.Transaction, replayed bool, err error) {
	t.UserID = userID
	if t.OccurredAt.IsZero() {
		t.OccurredAt = time.Now()
	}

	t.OccurredAt = t.OccurredAt.UTC()

	t.IdempotencyKey = &key
	t.RequestHash = &hash

	stored, created, err := s.repo.CreateIdempotent(ctx, &t)
	if err != nil {
		return model.Transaction{}, false, err
	}

	if created {
		return stored, false, nil
	}

	if stored.RequestHash == nil || *stored.RequestHash != hash {
		return model.Transaction{}, false, apperr.ErrIdempotencyKeyReused
	}

	return stored, true, nil
}

func (s *TransactionService) Get(ctx context.Context, userID, id int64) (model.Transaction, error) {
	return s.repo.GetByID(ctx, userID, id)
}

// Update меняет присланные поля. Категорию можно сменить только на другую того же вида.
// При remember следующие импорты отнесут операции с таким же названием к этой категории,
// старые операции не меняются.
func (s *TransactionService) Update(
	ctx context.Context,
	userID, id int64,
	p model.TransactionPatch,
	remember bool,
) (model.Transaction, error) {
	if p.Amount != nil && *p.Amount <= 0 {
		return model.Transaction{}, apperr.ErrInvalidAmount
	}

	if p.OccurredAt != nil {
		// Postgres хранит микросекунды. Без обрезки в событии и в таблице было бы разное время,
		// а на границе месяца и разный месяц.
		at := p.OccurredAt.UTC().Truncate(time.Microsecond)
		p.OccurredAt = &at
	}

	if p.TransferAccountID != nil && *p.TransferAccountID != 0 {
		t, err := s.repo.GetByID(ctx, userID, id)
		if err != nil {
			return model.Transaction{}, err
		}

		if err := s.checkTransfer(ctx, userID, t.AccountID, *p.TransferAccountID); err != nil {
			return model.Transaction{}, err
		}
	}

	var rule *categorymodel.RuleKey
	if p.CategoryID != nil {
		t, err := s.repo.GetByID(ctx, userID, id)
		if err != nil {
			return model.Transaction{}, err
		}

		if err := s.checkCategory(ctx, userID, *p.CategoryID, t.Kind); err != nil {
			return model.Transaction{}, err
		}

		if remember {
			rule = &categorymodel.RuleKey{MerchantKey: categorymodel.MerchantKey(t.Description), Kind: t.Kind}
			if rule.MerchantKey == "" {
				return model.Transaction{}, apperr.ErrNothingToRemember
			}
		}
	}

	return s.repo.Update(ctx, userID, id, p, rule)
}

func (s *TransactionService) checkCategory(ctx context.Context, userID, categoryID int64, kind string) error {
	cat, err := s.categories.GetByID(ctx, userID, categoryID)
	if errors.Is(err, apperr.ErrNotFound) {
		return apperr.ErrCategoryNotFound
	}

	if err != nil {
		return err
	}

	if cat.Kind != kind {
		return apperr.ErrCategoryKind
	}

	return nil
}

func (s *TransactionService) Delete(ctx context.Context, userID, id int64) error {
	return s.repo.Delete(ctx, userID, id)
}

func (s *TransactionService) List(
	ctx context.Context,
	userID int64,
	f model.TransactionFilter,
) ([]model.Transaction, error) {
	if f.Limit <= 0 {
		f.Limit = model.DefaultPageLimit
	}

	if f.Limit > maxPageLimit {
		f.Limit = maxPageLimit
	}

	return s.repo.List(ctx, userID, f)
}
