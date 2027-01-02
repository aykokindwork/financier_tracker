package service

import (
	"context"
	"fmt"
	"io"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	accountmodel "github.com/aykokindwork/financier_tracker/internal/features/account/model"
	categorymodel "github.com/aykokindwork/financier_tracker/internal/features/category/model"
	"github.com/aykokindwork/financier_tracker/internal/features/importer/model"
	transactionmodel "github.com/aykokindwork/financier_tracker/internal/features/transaction/model"
	"github.com/aykokindwork/financier_tracker/internal/platform/app/apperr"
)

type fakeImportRepo struct {
	mu       sync.Mutex
	existing map[string]string // ключ -> хеш уже «сохранённых» строк
	batches  [][]transactionmodel.Transaction
}

func (f *fakeImportRepo) CreateBatch(_ context.Context, txs []transactionmodel.Transaction) (int, []int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.batches = append(f.batches, txs)
	inserted := 0
	var skipped []int
	for i, t := range txs {
		if _, ok := f.existing[*t.IdempotencyKey]; ok {
			skipped = append(skipped, i)
			continue
		}

		f.existing[*t.IdempotencyKey] = *t.RequestHash
		inserted++
	}

	return inserted, skipped, nil
}

func (f *fakeImportRepo) HashesByKeys(_ context.Context, _ int64, keys []string) (map[string]string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := map[string]string{}
	for _, k := range keys {
		if h, ok := f.existing[k]; ok {
			out[k] = h
		}
	}

	return out, nil
}

// Второй вызов падает, остальные висят, пока не отменят контекст.
type failingImportRepo struct {
	calls atomic.Int32
}

func (f *failingImportRepo) CreateBatch(ctx context.Context, _ []transactionmodel.Transaction) (int, []int, error) {
	if f.calls.Add(1) == 2 {
		return 0, nil, io.ErrUnexpectedEOF
	}

	<-ctx.Done()
	return 0, nil, ctx.Err()
}

func (f *failingImportRepo) HashesByKeys(context.Context, int64, []string) (map[string]string, error) {
	return nil, nil
}

func TestImport_DBFailureStopsPipeline(t *testing.T) {
	repo := &failingImportRepo{}
	svc := NewImportService(repo,
		listAccounts{{ID: 1, UserID: owner, Name: "Card"}},
		listCategories{{ID: 1, UserID: owner, Name: "Food", Kind: categorymodel.CategoryKindExpense}},
		10, 4)
	rows := make([]string, 5000)
	for i := range rows {
		rows[i] = "2026-12-20,Card,Food,1,x"
	}

	done := make(chan error, 1)
	go func() {
		_, err := svc.Import(ctx, owner, "imp-1", csvFile(rows...))
		done <- err
	}()

	select {
	case err := <-done:
		require.ErrorIs(t, err, io.ErrUnexpectedEOF)
		require.LessOrEqual(t, repo.calls.Load(), int32(4))
	case <-time.After(2 * time.Second):
		t.Fatal("import hangs after DB failure")
	}
}

type listAccounts []accountmodel.Account

func (l listAccounts) ListByUserID(context.Context, int64) ([]accountmodel.Account, error) {
	return l, nil
}

type listCategories []categorymodel.Category

func (l listCategories) ListByUserID(context.Context, int64) ([]categorymodel.Category, error) {
	return l, nil
}

func newImportService(batchSize, workers int) (*ImportService, *fakeImportRepo) {
	repo := &fakeImportRepo{existing: map[string]string{}}
	svc := NewImportService(repo,
		listAccounts{{ID: 1, UserID: owner, Name: "Card"}},
		listCategories{
			{ID: 1, UserID: owner, Name: "Food", Kind: categorymodel.CategoryKindExpense},
			{ID: 2, UserID: owner, Name: "Salary", Kind: categorymodel.CategoryKindIncome},
		},
		batchSize, workers)
	return svc, repo
}

func csvFile(rows ...string) *strings.Reader {
	return strings.NewReader("occurred_at,account,category,amount,description\n" + strings.Join(rows, "\n") + "\n")
}

func TestImport_GoodAndBadRows(t *testing.T) {
	svc, repo := newImportService(500, 1)

	res, err := svc.Import(ctx, owner, "imp-1", csvFile(
		"2026-12-20,Card,Food,12.50,milk",    // строка 2: ок
		"2026-12-20,Card,Salary,1000,salary", // строка 3: ок
		"2026-12-21,Card,Food,abc,broken",    // строка 4: плохая сумма
		"2026-12-21,Card,Taxi,5,ride",        // строка 5: нет категории
		"2026-12-21,Wallet,Food,5,x",         // строка 6: нет счёта
	))

	require.NoError(t, err)
	require.Equal(t, 5, res.TotalRows)
	require.Equal(t, 2, res.Imported)
	require.Equal(t, 3, res.Failed)
	require.Equal(t, []model.ImportRowError{
		{Line: 4, Code: "invalid_amount", Message: apperr.ErrAmountFormat.Message},
		{Line: 5, Code: "unknown_category", Message: apperr.ErrRowUnknownCategory.Message},
		{Line: 6, Code: "unknown_account", Message: apperr.ErrRowUnknownAccount.Message},
	}, res.Errors)

	saved := repo.batches[0]
	require.Len(t, saved, 2)
	require.Equal(t, categorymodel.CategoryKindExpense, saved[0].Kind, "тип берётся из категории")
	require.EqualValues(t, 1250, saved[0].Amount)
	require.Equal(t, categorymodel.CategoryKindIncome, saved[1].Kind)
	require.EqualValues(t, 100000, saved[1].Amount)
	require.Equal(t, owner, saved[0].UserID)
}

func TestImport_ReuploadWithSameKeyGivesDuplicates(t *testing.T) {
	svc, repo := newImportService(500, 1)
	rows := []string{"2026-12-20,Card,Food,12.50,milk", "2026-12-20,Card,Food,1,bread"}

	_, err := svc.Import(ctx, owner, "imp-1", csvFile(rows...))
	require.NoError(t, err)
	res, err := svc.Import(ctx, owner, "imp-1", csvFile(rows...))

	require.NoError(t, err)
	require.Equal(t, 0, res.Imported)
	require.Equal(t, 2, res.Duplicates)
	require.Equal(t, 0, res.Failed)
	require.Len(t, repo.existing, 2, "дублей в хранилище нет")
}

func TestImport_SameKeyDifferentContentIsRowError(t *testing.T) {
	svc, _ := newImportService(500, 1)
	_, err := svc.Import(ctx, owner, "imp-1", csvFile(
		"2026-12-20,Card,Food,12.50,milk",
		"2026-12-20,Card,Food,1,bread"))
	require.NoError(t, err)

	res, err := svc.Import(ctx, owner, "imp-1", csvFile(
		"2026-12-20,Card,Food,99,milk", // строка 2 изменена
		"2026-12-20,Card,Food,1,bread"))

	require.NoError(t, err)
	require.Equal(t, 1, res.Duplicates)
	require.Equal(t, 1, res.Failed)
	require.Equal(t, 2, res.Errors[0].Line)
	require.Equal(t, "idempotency_key_reused", res.Errors[0].Code)
}

func TestImport_DifferentKeysAreIndependentImports(t *testing.T) {
	svc, repo := newImportService(500, 1)
	rows := []string{"2026-12-20,Card,Food,12.50,milk"}

	_, err := svc.Import(ctx, owner, "imp-1", csvFile(rows...))
	require.NoError(t, err)
	res, err := svc.Import(ctx, owner, "imp-2", csvFile(rows...))

	require.NoError(t, err)
	require.Equal(t, 1, res.Imported)
	require.Len(t, repo.existing, 2)
}

func TestImport_SplitsIntoBatches(t *testing.T) {
	svc, repo := newImportService(2, 1)
	rows := make([]string, 5)
	for i := range rows {
		rows[i] = fmt.Sprintf("2026-12-20,Card,Food,%d,row", i+1)
	}

	res, err := svc.Import(ctx, owner, "imp-1", csvFile(rows...))

	require.NoError(t, err)
	require.Equal(t, 5, res.Imported)
	require.Len(t, repo.batches, 3)
	require.Len(t, repo.batches[0], 2)
	require.Len(t, repo.batches[1], 2)
	require.Len(t, repo.batches[2], 1)
}

func TestImport_ReportedErrorsAreCappedButAllCounted(t *testing.T) {
	svc, _ := newImportService(500, 1)
	rows := make([]string, 150)
	for i := range rows {
		rows[i] = "2026-12-20,Card,Food,abc,x"
	}

	res, err := svc.Import(ctx, owner, "imp-1", csvFile(rows...))

	require.NoError(t, err)
	require.Equal(t, 150, res.TotalRows)
	require.Equal(t, 150, res.Failed)
	require.Len(t, res.Errors, 100)
	require.Equal(t, 2, res.Errors[0].Line)
}

func TestImport_FileLevelErrors(t *testing.T) {
	svc, repo := newImportService(500, 1)

	_, err := svc.Import(ctx, owner, "  ", csvFile("2026-12-20,Card,Food,1,x"))
	require.ErrorIs(t, err, apperr.ErrIdempotencyKeyRequired)

	_, err = svc.Import(ctx, owner, "imp-1", strings.NewReader("a,b,c\n1,2,3\n"))
	require.ErrorIs(t, err, apperr.ErrCSVInvalidHeader)

	require.Empty(t, repo.batches)
}

func TestImport_StopsWhenContextIsCancelled(t *testing.T) {
	svc, repo := newImportService(500, 1)
	cctx, cancel := context.WithCancel(ctx)
	cancel()

	_, err := svc.Import(cctx, owner, "imp-1", csvFile("2026-12-20,Card,Food,1,x"))

	require.ErrorIs(t, err, context.Canceled)
	require.Empty(t, repo.batches)
}

func TestNewRowError(t *testing.T) {
	require.Equal(t,
		model.ImportRowError{
			Line:    42,
			Code:    "invalid_amount",
			Message: apperr.ErrAmountFormat.Message,
		},
		newRowError(42, apperr.ErrAmountFormat))

	wrapped := fmt.Errorf("row context: %w", apperr.ErrRowUnknownAccount)
	require.Equal(t, "unknown_account", newRowError(5, wrapped).Code, "обёрнутые ошибки тоже распознаются")

	unknown := newRowError(1, fmt.Errorf("boom"))
	require.Equal(t, "internal", unknown.Code)
	require.NotContains(t, unknown.Message, "boom", "внутренний текст не утекает в отчёт")
}

func TestImport_ParallelMatchesSequential(t *testing.T) {
	rows := make([]string, 5000)
	for i := range rows {
		switch {
		case i%7 == 0:
			rows[i] = "2026-12-20,Card,Food,abc,bad amount"
		case i%11 == 0:
			rows[i] = "2026-12-20,Card,Taxi,5,unknown category"
		default:
			rows[i] = fmt.Sprintf("2026-12-20,Card,Food,%d,row %d", i%500+1, i)
		}
	}

	seqSvc, _ := newImportService(100, 1)
	parSvc, parRepo := newImportService(100, 8)

	seq, err := seqSvc.Import(ctx, owner, "imp-1", csvFile(rows...))
	require.NoError(t, err)
	par, err := parSvc.Import(ctx, owner, "imp-1", csvFile(rows...))
	require.NoError(t, err)

	require.Equal(t, seq, par, "параллельный результат совпадает с последовательным")
	require.Equal(t, seq.Imported, len(parRepo.existing))
	require.Greater(t, seq.Failed, maxReportedErrors, "ошибок больше лимита отчёта")
	require.Len(t, par.Errors, maxReportedErrors)
}

func TestImport_ParallelRerunGivesAllDuplicates(t *testing.T) {
	svc, repo := newImportService(50, 8)
	rows := make([]string, 1000)
	for i := range rows {
		rows[i] = fmt.Sprintf("2026-12-20,Card,Food,%d,row %d", i+1, i)
	}

	first, err := svc.Import(ctx, owner, "imp-1", csvFile(rows...))
	require.NoError(t, err)
	second, err := svc.Import(ctx, owner, "imp-1", csvFile(rows...))
	require.NoError(t, err)

	require.Equal(t, 1000, first.Imported)
	require.Equal(t, 0, second.Imported)
	require.Equal(t, 1000, second.Duplicates)
	require.Equal(t, 0, second.Failed)
	require.Len(t, repo.existing, 1000)
}
