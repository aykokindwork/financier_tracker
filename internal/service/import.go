package service

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"sort"
	"strconv"

	"golang.org/x/sync/errgroup"

	"github.com/aykokindwork/financier_tracker/internal/model"
	"github.com/aykokindwork/financier_tracker/internal/platform/app/apperr"
	"github.com/aykokindwork/financier_tracker/internal/platform/app/csvfile"
)

const (
	defaultImportBatchSize = 500
	defaultImportWorkers   = 4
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
	workers    int
}

func NewImportService(
	repo ImportTxRepo,
	accounts AccountLister,
	categories CategoryLister,
	batchSize,
	workers int,
) *ImportService {
	if batchSize <= 0 {
		batchSize = defaultImportBatchSize
	}

	if workers <= 0 {
		workers = defaultImportWorkers
	}

	return &ImportService{
		repo:       repo,
		accounts:   accounts,
		categories: categories,
		batchSize:  batchSize,
		workers:    workers,
	}
}

// importJob это пачка строк для вставки; lines[i] номер строки файла для txs[i].
type importJob struct {
	txs   []model.Transaction
	lines []int
}

func (s *ImportService) Import(
	ctx context.Context,
	userID int64,
	key string,
	src io.Reader,
) (model.ImportResult, error) {
	key, err := normalizeKey(key)
	if err != nil {
		return model.ImportResult{}, err
	}

	accountByName, categoryByName, err := s.loadNames(ctx, userID)
	if err != nil {
		return model.ImportResult{}, err
	}

	rd, err := csvfile.NewReader(src)
	if err != nil {
		return model.ImportResult{}, err
	}

	sum := sha256.Sum256([]byte(key))
	keyPrefix := "import:" + hex.EncodeToString(sum[:16]) + "#"

	g, gctx := errgroup.WithContext(ctx)
	jobs := make(chan importJob, s.workers) // небольшая очередь: читатель не убегает далеко вперёд

	// Читатель единственный отправитель в jobs, поэтому он же закрывает канал.
	var parsed model.ImportResult
	g.Go(func() error {
		defer close(jobs)
		return s.readAndBatch(
			gctx,
			userID,
			keyPrefix,
			rd,
			accountByName,
			categoryByName,
			&parsed,
			jobs,
		)
	})

	// У каждого воркера свой результат, общих изменяемых переменных нет.
	results := make([]model.ImportResult, s.workers)
	for w := 0; w < s.workers; w++ {
		w := w
		g.Go(func() error {
			for job := range jobs { // цикл заканчивается, когда канал закрыт и опустошён
				if err := gctx.Err(); err != nil {
					return err
				}

				if err := s.insertBatch(gctx, userID, job, &results[w]); err != nil {
					return err
				}
			}

			return nil
		})
	}

	if err := g.Wait(); err != nil {
		return model.ImportResult{}, err
	}

	return mergeResults(append(results, parsed)...), nil
}

func (s *ImportService) loadNames(
	ctx context.Context,
	userID int64,
) (map[string]model.Account, map[string]model.Category, error) {
	accounts, err := s.accounts.ListByUserID(ctx, userID)
	if err != nil {
		return nil, nil, err
	}

	categories, err := s.categories.ListByUserID(ctx, userID)
	if err != nil {
		return nil, nil, err
	}

	accountByName := make(map[string]model.Account, len(accounts))
	for _, a := range accounts {
		accountByName[a.Name] = a
	}

	categoryByName := make(map[string]model.Category, len(categories))
	for _, c := range categories {
		categoryByName[c.Name] = c
	}

	return accountByName, categoryByName, nil
}

// readAndBatch читает файл, отсеивает плохие строки и отправляет пачки в jobs.
func (s *ImportService) readAndBatch(
	ctx context.Context,
	userID int64,
	keyPrefix string,
	rd *csvfile.Reader,
	accounts map[string]model.Account,
	categories map[string]model.Category,
	res *model.ImportResult,
	jobs chan<- importJob,
) error {
	newJob := func() importJob {
		return importJob{
			txs: make([]model.Transaction, 0, s.batchSize), lines: make([]int, 0, s.batchSize)}
	}
	batch := newJob()

	// После отправки пачка принадлежит воркеру, читатель создаёт новую и старую не трогает.
	send := func() error {
		if len(batch.txs) == 0 {
			return nil
		}

		select {
		case jobs <- batch:
			batch = newJob()
			return nil
		case <-ctx.Done(): // воркеры упали или клиент ушёл: не зависаем на отправке
			return ctx.Err()
		}
	}

	for {
		if err := ctx.Err(); err != nil {
			return err
		}

		row, line, err := rd.Next()
		if errors.Is(err, io.EOF) {
			break
		}

		res.TotalRows++

		if err != nil {
			if !isRowError(err) {
				return err
			}

			addRowError(res, line, err)
			continue
		}

		account, ok := accounts[row.Account]
		if !ok {
			addRowError(res, line, apperr.ErrRowUnknownAccount)
			continue
		}

		category, ok := categories[row.Category]
		if !ok {
			addRowError(res, line, apperr.ErrRowUnknownCategory)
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

		batch.txs = append(batch.txs, tx)
		batch.lines = append(batch.lines, line)
		if len(batch.txs) >= s.batchSize {
			if err := send(); err != nil {
				return err
			}
		}
	}

	return send()
}

// insertBatch вставляет пачку и записывает результат в res (он принадлежит только этому воркеру).
func (s *ImportService) insertBatch(
	ctx context.Context,
	userID int64,
	job importJob,
	res *model.ImportResult,
) error {
	inserted, skipped, err := s.repo.CreateBatch(ctx, job.txs)
	if err != nil {
		return err
	}

	res.Imported += inserted
	if len(skipped) == 0 {
		return nil
	}

	keys := make([]string, len(skipped))
	for i, idx := range skipped {
		keys[i] = *job.txs[idx].IdempotencyKey
	}

	hashes, err := s.repo.HashesByKeys(ctx, userID, keys)
	if err != nil {
		return err
	}

	for _, idx := range skipped {
		t := job.txs[idx]
		if hashes[*t.IdempotencyKey] == *t.RequestHash {
			res.Duplicates++
		} else {
			addRowError(res, job.lines[idx], apperr.ErrIdempotencyKeyReused)
		}
	}

	return nil
}

// mergeResults складывает частичные результаты. Failed точный; в списке до 100 ошибок по возрастанию строки.
// Ошибки читателя (разбор, имена) всегда точны. Ошибки воркеров (конфликт ключа) попадают в список,
// пока их не больше 100 на воркера.
func mergeResults(parts ...model.ImportResult) model.ImportResult {
	out := model.ImportResult{
		Errors: []model.ImportRowError{},
	}

	for _, p := range parts {
		out.TotalRows += p.TotalRows
		out.Imported += p.Imported
		out.Duplicates += p.Duplicates
		out.Failed += p.Failed
		out.Errors = append(out.Errors, p.Errors...)
	}

	sort.Slice(out.Errors, func(i, j int) bool {
		return out.Errors[i].Line < out.Errors[j].Line
	})

	if len(out.Errors) > maxReportedErrors {
		out.Errors = out.Errors[:maxReportedErrors]
	}

	return out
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
		return model.ImportRowError{
			Line:    line,
			Code:    ae.Code,
			Message: ae.Message,
		}
	}

	return model.ImportRowError{
		Line:    line,
		Code:    "internal",
		Message: "unexpected error",
	}
}
