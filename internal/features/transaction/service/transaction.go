package service

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"
	"time"

	accountmodel "github.com/aykokindwork/financier_tracker/internal/features/account/model"
	categorymodel "github.com/aykokindwork/financier_tracker/internal/features/category/model"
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
	ChangeCategory(ctx context.Context, userID, id, categoryID int64, remember *categorymodel.RuleKey) (model.Transaction, error)
}

type AccountReader interface {
	GetByID(ctx context.Context, userID, id int64) (accountmodel.Account, error)
}

type CategoryReader interface {
	GetByID(ctx context.Context, userID, id int64) (categorymodel.Category, error)
}

type TransactionService struct {
	repo       TransactionRepo
	accounts   AccountReader
	categories CategoryReader
}

func NewTransactionService(
	repo TransactionRepo,
	accounts AccountReader,
	categories CategoryReader,
) *TransactionService {
	return &TransactionService{
		repo:       repo,
		accounts:   accounts,
		categories: categories,
	}
}

func (s *TransactionService) Create(
	ctx context.Context,
	userID int64,
	key string,
	t model.Transaction,
) (model.Transaction, bool, error) {
	key, err := NormalizeKey(key)
	if err != nil {
		return model.Transaction{}, false, err
	}

	if t.Amount <= 0 {
		return model.Transaction{}, false, apperr.ErrInvalidAmount
	}

	hash := RequestHash(t)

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

	t.UserID = userID
	t.Kind = cat.Kind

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

// ChangeCategory меняет категорию на другую того же вида. При remember следующие импорты
// отнесут операции с таким же названием к этой категории, старые операции не меняются.
func (s *TransactionService) ChangeCategory(
	ctx context.Context,
	userID, id, categoryID int64,
	remember bool,
) (model.Transaction, error) {
	t, err := s.repo.GetByID(ctx, userID, id)
	if err != nil {
		return model.Transaction{}, err
	}

	cat, err := s.categories.GetByID(ctx, userID, categoryID)
	if err != nil {
		if errors.Is(err, apperr.ErrNotFound) {
			return model.Transaction{}, apperr.ErrCategoryNotFound
		}

		return model.Transaction{}, err
	}

	if cat.Kind != t.Kind {
		return model.Transaction{}, apperr.ErrCategoryKind
	}

	var rule *categorymodel.RuleKey
	if remember {
		rule = &categorymodel.RuleKey{MerchantKey: categorymodel.MerchantKey(t.Description), Kind: t.Kind}
		if rule.MerchantKey == "" {
			return model.Transaction{}, apperr.ErrNothingToRemember
		}
	}

	return s.repo.ChangeCategory(ctx, userID, id, categoryID, rule)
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

const maxKeyLen = 255

// RequestHash это отпечаток тела запроса: по нему видно, что под старым ключом прислали другую операцию.
func RequestHash(t model.Transaction) string {
	occurred := ""
	if !t.OccurredAt.IsZero() {
		occurred = t.OccurredAt.UTC().Format(time.RFC3339Nano)
	}

	payload, _ := json.Marshal(struct {
		AccountID   int64  `json:"a"`
		CategoryID  int64  `json:"c"`
		Amount      int64  `json:"m"`
		OccurredAt  string `json:"o"`
		Description string `json:"d"`
	}{t.AccountID, t.CategoryID, t.Amount, occurred, t.Description})
	sum := sha256.Sum256(payload)
	return hex.EncodeToString(sum[:])
}

// NormalizeKey проверяет Idempotency-Key.
func NormalizeKey(key string) (string, error) {
	key = strings.TrimSpace(key)
	switch {
	case key == "":
		return "", apperr.ErrIdempotencyKeyRequired
	case len(key) > maxKeyLen:
		return "", apperr.ErrIdempotencyKeyInvalid
	}

	return key, nil
}
