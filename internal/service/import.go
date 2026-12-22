package service

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"strconv"

	"github.com/aykokindwork/financier_tracker/internal/model"
	"github.com/aykokindwork/financier_tracker/internal/platform/apperr"
	"github.com/aykokindwork/financier_tracker/internal/platform/csvfile"
)

const (
	defaultImportBatchSize = 500
	maxReportedErrors      = 100
)

type ImportTxRepo interface {
	CreateBatch(ctx context.Context, txs []model.Transaction) (inserted int, skipped []int, err error)
	HashesByKeys(ctx context.Context, userID int64, keys []string) (map[string]string, error)
}

type AccountLister interface {
	ListByUserID(ctx context.Context, userID int64) ([]model.Account, error)
}

type CategoryLister interface {
	ListByUserID(ctx context.Context, userID int64) ([]model.Category, error)
}

type ImportService struct {
	repo       ImportTxRepo
	accounts   AccountLister
	categories CategoryLister
	batchSize  int
}

func NewImportService(repo ImportTxRepo, accounts AccountLister, categories CategoryLister, batchSize int) *ImportService {
	if batchSize <= 0 {
		batchSize = defaultImportBatchSize
	}
	return &ImportService{repo: repo, accounts: accounts, categories: categories, batchSize: batchSize}
}

// Import читает CSV потоком и сохраняет строки пачками. Пока всё в одной горутине.
func (s *ImportService) Import(ctx context.Context, userID int64, key string, src io.Reader) (model.ImportResult, error) {
	key, err := normalizeKey(key)
	if err != nil {
		return model.ImportResult{}, err
	}

	accounts, err := s.accounts.ListByUserID(ctx, userID)
	if err != nil {
		return model.ImportResult{}, err
	}
	categories, err := s.categories.ListByUserID(ctx, userID)
	if err != nil {
		return model.ImportResult{}, err
	}
	accountByName := make(map[string]model.Account, len(accounts))
	for _, a := range accounts {
		accountByName[a.Name] = a
	}
	categoryByName := make(map[string]model.Category, len(categories))
	for _, c := range categories {
		categoryByName[c.Name] = c
	}

	rd, err := csvfile.NewReader(src)
	if err != nil {
		return model.ImportResult{}, err
	}

	sum := sha256.Sum256([]byte(key))
	keyPrefix := "import:" + hex.EncodeToString(sum[:16]) + "#"

	res := model.ImportResult{Errors: []model.ImportRowError{}}
	batch := make([]model.Transaction, 0, s.batchSize)
	lines := make([]int, 0, s.batchSize) // номер строки файла для каждой строки пачки

	flush := func() error {
		if len(batch) == 0 {
			return nil
		}
		inserted, skipped, err := s.repo.CreateBatch(ctx, batch)
		if err != nil {
			return err
		}
		res.Imported += inserted

		if len(skipped) > 0 {
			keys := make([]string, len(skipped))
			for i, idx := range skipped {
				keys[i] = *batch[idx].IdempotencyKey
			}
			hashes, err := s.repo.HashesByKeys(ctx, userID, keys)
			if err != nil {
				return err
			}
			for _, idx := range skipped {
				t := batch[idx]
				if hashes[*t.IdempotencyKey] == *t.RequestHash {
					res.Duplicates++
				} else {
					addRowError(&res, lines[idx], apperr.ErrIdempotencyKeyReused)
				}
			}
		}
		batch = make([]model.Transaction, 0, s.batchSize)
		lines = make([]int, 0, s.batchSize)
		return nil
	}

	for {
		if err := ctx.Err(); err != nil { // клиент ушёл: останавливаемся
			return model.ImportResult{}, err
		}

		row, line, err := rd.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		res.TotalRows++
		if err != nil {
			if !isRowError(err) {
				return model.ImportResult{}, err
			}
			addRowError(&res, line, err)
			continue
		}

		account, ok := accountByName[row.Account]
		if !ok {
			addRowError(&res, line, apperr.ErrRowUnknownAccount)
			continue
		}
		category, ok := categoryByName[row.Category]
		if !ok {
			addRowError(&res, line, apperr.ErrRowUnknownCategory)
			continue
		}

		tx := model.Transaction{
			UserID:      userID,
			AccountID:   account.ID,
			CategoryID:  category.ID,
			Kind:        category.Kind,
			Amount:      row.Amount,
			OccurredAt:  row.OccurredAt,
			Description: row.Description,
		}
		rowKey := keyPrefix + strconv.Itoa(line)
		hash := requestHash(tx)
		tx.IdempotencyKey = &rowKey
		tx.RequestHash = &hash

		batch = append(batch, tx)
		lines = append(lines, line)
		if len(batch) >= s.batchSize {
			if err := flush(); err != nil {
				return model.ImportResult{}, err
			}
		}
	}

	if err := flush(); err != nil {
		return model.ImportResult{}, err
	}
	return res, nil
}

func isRowError(err error) bool {
	var ae *apperr.Error
	return errors.As(err, &ae)
}

func addRowError(res *model.ImportResult, line int, err error) {
	res.Failed++
	if len(res.Errors) < maxReportedErrors {
		res.Errors = append(res.Errors, newRowError(line, err))
	}
}

func newRowError(line int, err error) model.ImportRowError {
	var ae *apperr.Error
	if errors.As(err, &ae) {
		return model.ImportRowError{Line: line, Code: ae.Code, Message: ae.Message}
	}
	return model.ImportRowError{Line: line, Code: "internal", Message: "unexpected error"}
}
