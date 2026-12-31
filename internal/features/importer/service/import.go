package service

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"sort"
	"strconv"

	"go.opentelemetry.io/otel/attribute"
	"golang.org/x/sync/errgroup"

	accountmodel "github.com/aykokindwork/financier_tracker/internal/features/account/model"
	categorymodel "github.com/aykokindwork/financier_tracker/internal/features/category/model"
	"github.com/aykokindwork/financier_tracker/internal/features/importer/model"
	transactionmodel "github.com/aykokindwork/financier_tracker/internal/features/transaction/model"
	transactionservice "github.com/aykokindwork/financier_tracker/internal/features/transaction/service"
	"github.com/aykokindwork/financier_tracker/internal/platform/app/apperr"
	"github.com/aykokindwork/financier_tracker/internal/platform/app/csvfile"
	"github.com/aykokindwork/financier_tracker/internal/platform/observability/tracing"
)

const (
	defaultImportBatchSize = 500
	defaultImportWorkers   = 4
	maxReportedErrors      = 100
)

type ImportTxRepo interface {
	CreateBatch(ctx context.Context, txs []transactionmodel.Transaction) (inserted int, skipped []int, err error)
	HashesByKeys(ctx context.Context, userID int64, keys []string) (map[string]string, error)
}

type AccountLister interface {
	ListByUserID(ctx context.Context, userID int64) ([]accountmodel.Account, error)
}

type CategoryLister interface {
	ListByUserID(ctx context.Context, userID int64) ([]categorymodel.Category, error)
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
	txs   []transactionmodel.Transaction
	lines []int

	uncategorized []bool // txs[i] попала в категорию по умолчанию; nil, если это не считаем
}

func (s *ImportService) Import(
	ctx context.Context,
	userID int64,
	key string,
	src io.Reader,
) (model.ImportResult, error) {
	key, err := transactionservice.NormalizeKey(key)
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

	var parsed model.ImportResult
	results, err := insertJobs(ctx, s.repo, userID, s.workers, func(ctx context.Context, jobs chan<- importJob) error {
		return s.readAndBatch(
			ctx,
			userID,
			keyPrefix,
			rd,
			accountByName,
			categoryByName,
			&parsed,
			jobs,
		)
	})
	if err != nil {
		return model.ImportResult{}, err
	}

	return mergeResults(append(results, parsed)...), nil
}

// insertJobs запускает produce, который отправляет пачки, и workers воркеров, которые их вставляют.
// Возвращает результат каждого воркера. Канал закрывает сама, produce этого делать не должен.
func insertJobs(
	ctx context.Context,
	repo ImportTxRepo,
	userID int64,
	workers int,
	produce func(ctx context.Context, jobs chan<- importJob) error,
) ([]model.ImportResult, error) {
	g, gctx := errgroup.WithContext(ctx)
	jobs := make(chan importJob, workers) // небольшая очередь: читатель не убегает далеко вперёд

	// Читатель единственный отправитель в jobs, поэтому он же закрывает канал.
	g.Go(func() error {
		defer close(jobs)
		return produce(gctx, jobs)
	})

	// У каждого воркера свой результат, общих изменяемых переменных нет.
	results := make([]model.ImportResult, workers)
	for w := range workers {
		g.Go(func() error {
			for job := range jobs { // цикл заканчивается, когда канал закрыт и опустошён
				if err := gctx.Err(); err != nil {
					return err
				}

				if err := insertBatch(gctx, repo, userID, job, &results[w]); err != nil {
					return err
				}
			}

			return nil
		})
	}

	if err := g.Wait(); err != nil {
		return nil, err
	}

	return results, nil
}

func (s *ImportService) loadNames(
	ctx context.Context,
	userID int64,
) (map[string]accountmodel.Account, map[string]categorymodel.Category, error) {
	accounts, err := s.accounts.ListByUserID(ctx, userID)
	if err != nil {
		return nil, nil, err
	}

	categories, err := s.categories.ListByUserID(ctx, userID)
	if err != nil {
		return nil, nil, err
	}

	accountByName := make(map[string]accountmodel.Account, len(accounts))
	for _, a := range accounts {
		accountByName[a.Name] = a
	}

	categoryByName := make(map[string]categorymodel.Category, len(categories))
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
	accounts map[string]accountmodel.Account,
	categories map[string]categorymodel.Category,
	res *model.ImportResult,
	jobs chan<- importJob,
) error {
	newJob := func() importJob {
		return importJob{
			txs: make([]transactionmodel.Transaction, 0, s.batchSize), lines: make([]int, 0, s.batchSize)}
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

		tx := transactionmodel.Transaction{
			UserID:      userID,
			AccountID:   account.ID,
			CategoryID:  category.ID,
			Kind:        category.Kind,
			Amount:      row.Amount,
			OccurredAt:  row.OccurredAt,
			Description: row.Description,
		}

		rowKey := keyPrefix + strconv.Itoa(line)
		hash := transactionservice.RequestHash(tx)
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
func insertBatch(
	ctx context.Context,
	repo ImportTxRepo,
	userID int64,
	job importJob,
	res *model.ImportResult,
) (err error) {
	var inserted int
	var skipped []int
	ctx, end := tracing.Start(ctx, "import.insert_batch")
	defer func() {
		end(err,
			attribute.Int("rows", len(job.txs)),
			attribute.Int("inserted", inserted),
			attribute.Int("skipped", len(skipped)))
	}()

	inserted, skipped, err = repo.CreateBatch(ctx, job.txs)
	if err != nil {
		return err
	}

	res.Imported += inserted
	res.Uncategorized += countUncategorized(job, skipped)
	if len(skipped) == 0 {
		return nil
	}

	keys := make([]string, len(skipped))
	for i, idx := range skipped {
		keys[i] = *job.txs[idx].IdempotencyKey
	}

	hashes, err := repo.HashesByKeys(ctx, userID, keys)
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

// countUncategorized считает вставленные операции с категорией по умолчанию.
func countUncategorized(job importJob, skipped []int) int {
	n := 0
	for _, u := range job.uncategorized {
		if u {
			n++
		}
	}

	for _, idx := range skipped {
		if job.uncategorized != nil && job.uncategorized[idx] {
			n--
		}
	}

	return n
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
		out.Pending += p.Pending
		out.Uncategorized += p.Uncategorized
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
