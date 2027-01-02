package service

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"maps"
	"slices"
	"time"

	"go.opentelemetry.io/otel/attribute"

	accountmodel "github.com/aykokindwork/financier_tracker/internal/features/account/model"
	categorymodel "github.com/aykokindwork/financier_tracker/internal/features/category/model"
	"github.com/aykokindwork/financier_tracker/internal/features/importer/model"
	transactionmodel "github.com/aykokindwork/financier_tracker/internal/features/transaction/model"
	"github.com/aykokindwork/financier_tracker/internal/platform/app/apperr"
	"github.com/aykokindwork/financier_tracker/internal/platform/app/kaspifile"
	"github.com/aykokindwork/financier_tracker/internal/platform/observability/tracing"
)

const kaspiCurrency = "KZT"

type KaspiAccountRepo interface {
	GetByID(ctx context.Context, userID, id int64) (accountmodel.Account, error)
	OfferOpening(ctx context.Context, userID, id, amount int64, date time.Time) (a accountmodel.Account, taken bool, err error)
}

type KaspiTxRepo interface {
	ImportTxRepo
	SimilarFinder
	SumByAccount(ctx context.Context, userID, accountID int64, from, to time.Time) (int64, error)
}

type KaspiCategoryRepo interface {
	ListByUserID(ctx context.Context, userID int64) ([]categorymodel.Category, error)
	Ensure(ctx context.Context, userID int64, want []categorymodel.Category) (map[string]categorymodel.Category, error)
}

// RuleLister возвращает правила пользователя.
type RuleLister interface {
	ListByUserID(ctx context.Context, userID int64) (map[categorymodel.RuleKey]categorymodel.Category, error)
}

type KaspiImportService struct {
	repo       KaspiTxRepo
	accounts   KaspiAccountRepo
	categories KaspiCategoryRepo
	rules      RuleLister
	batchSize  int
	workers    int
}

func NewKaspiImportService(
	repo KaspiTxRepo,
	accounts KaspiAccountRepo,
	categories KaspiCategoryRepo,
	rules RuleLister,
	batchSize,
	workers int,
) *KaspiImportService {
	if batchSize <= 0 {
		batchSize = defaultImportBatchSize
	}

	if workers <= 0 {
		workers = defaultImportWorkers
	}

	return &KaspiImportService{
		repo:       repo,
		accounts:   accounts,
		categories: categories,
		rules:      rules,
		batchSize:  batchSize,
		workers:    workers,
	}
}

// Preview разбирает выписку и ничего не пишет в базу.
func (s *KaspiImportService) Preview(
	ctx context.Context,
	userID, accountID int64,
	src io.ReaderAt,
	size int64,
) (model.KaspiPreview, error) {
	account, st, err := s.parse(ctx, userID, accountID, src, size)
	if err != nil {
		return model.KaspiPreview{}, err
	}

	categories, _, err := s.classify(ctx, userID, st.Operations)
	if err != nil {
		return model.KaspiPreview{}, err
	}

	out := toKaspiPreview(st)
	for i, c := range categories {
		out.Operations[i].Category = c.Name
	}

	saved, err := s.saved(ctx, userID, accountID, st.Operations)
	if err != nil {
		return model.KaspiPreview{}, err
	}

	similar, err := s.similar(ctx, userID, accountID, st.Operations, saved)
	if err != nil {
		return model.KaspiPreview{}, err
	}

	out.Similar = len(similar)
	var unsaved []kaspifile.Operation
	for i, op := range st.Operations {
		out.Operations[i].Duplicate = saved[i]
		out.Operations[i].SimilarTo = similar[i]
		if !saved[i] {
			unsaved = append(unsaved, op)
		}
	}

	out.Balance, err = s.previewBalance(ctx, account, st, unsaved)
	return out, err
}

// Import сохраняет операции выписки. Уже сохранённые пропускает и считает дублями.
func (s *KaspiImportService) Import(
	ctx context.Context,
	userID, accountID int64,
	src io.ReaderAt,
	size int64,
) (model.ImportResult, error) {
	_, st, err := s.parse(ctx, userID, accountID, src, size)
	if err != nil {
		return model.ImportResult{}, err
	}

	// Итоги не сошлись или их нет: какую-то операцию могли потерять, поэтому не сохраняем ничего.
	if st.Totals == nil || !st.Totals.Match {
		return model.ImportResult{}, apperr.ErrKaspiTotalsMismatch
	}

	saved, err := s.saved(ctx, userID, accountID, st.Operations)
	if err != nil {
		return model.ImportResult{}, err
	}

	similar, err := s.similar(ctx, userID, accountID, st.Operations, saved)
	if err != nil {
		return model.ImportResult{}, err
	}

	categories, uncategorized, err := s.classify(ctx, userID, st.Operations)
	if err != nil {
		return model.ImportResult{}, err
	}

	if err := s.createMissing(ctx, userID, categories); err != nil {
		return model.ImportResult{}, err
	}

	results, err := insertJobs(ctx, s.repo, userID, s.workers, func(ctx context.Context, jobs chan<- importJob) error {
		return s.sendBatches(ctx, userID, accountID, st.Operations, categories, uncategorized, jobs)
	})
	if err != nil {
		return model.ImportResult{}, err
	}

	parsed := model.ImportResult{
		TotalRows: len(st.Operations) + st.Pending + len(st.Errors),
		Pending:   st.Pending,
	}
	for _, e := range st.Errors {
		addRowError(&parsed, e.Row, e.Err)
	}

	out := mergeResults(append(results, parsed)...)
	out.Similar = len(similar)
	out.Balance, err = s.applyBalance(ctx, userID, accountID, st)
	return out, err
}

// parse проверяет счёт и разбирает файл.
func (s *KaspiImportService) parse(
	ctx context.Context,
	userID, accountID int64,
	src io.ReaderAt,
	size int64,
) (accountmodel.Account, kaspifile.Statement, error) {
	account, err := s.accounts.GetByID(ctx, userID, accountID)
	if err != nil {
		if errors.Is(err, apperr.ErrNotFound) {
			return account, kaspifile.Statement{}, apperr.ErrAccountNotFound
		}

		return account, kaspifile.Statement{}, err
	}

	if account.Currency != kaspiCurrency {
		return account, kaspifile.Statement{}, apperr.ErrKaspiAccountCurrency
	}

	_, end := tracing.Start(ctx, "kaspi.parse")
	st, err := kaspifile.Parse(src, size)
	end(err,
		attribute.Int64("file.bytes", size),
		attribute.Int("operations", len(st.Operations)),
		attribute.Int("pending", st.Pending),
		attribute.Int("failed", len(st.Errors)))
	return account, st, err
}

// classify выбирает категорию каждой операции. В базу не пишет.
func (s *KaspiImportService) classify(
	ctx context.Context,
	userID int64,
	ops []kaspifile.Operation,
) (categories []categorymodel.Category, uncategorized []bool, err error) {
	ctx, end := tracing.Start(ctx, "kaspi.classify")
	defer func() { end(err, attribute.Int("operations", len(ops))) }()

	rules, err := s.rules.ListByUserID(ctx, userID)
	if err != nil {
		return nil, nil, err
	}

	existing, err := s.categories.ListByUserID(ctx, userID)
	if err != nil {
		return nil, nil, err
	}

	k := kaspiClassifier{rules: rules, existing: make(map[string]categorymodel.Category, len(existing))}
	for _, c := range existing {
		k.existing[c.Name] = c
	}

	categories = make([]categorymodel.Category, len(ops))
	uncategorized = make([]bool, len(ops))
	for i, op := range ops {
		categories[i], uncategorized[i], err = k.classify(op)
		if err != nil {
			return nil, nil, err
		}
	}

	return categories, uncategorized, nil
}

// createMissing создаёт категории, которых ещё нет, и проставляет их ID в categories.
func (s *KaspiImportService) createMissing(ctx context.Context, userID int64, categories []categorymodel.Category) error {
	missing := map[string]categorymodel.Category{}
	for _, c := range categories {
		if c.ID == 0 {
			missing[c.Name] = c
		}
	}

	if len(missing) == 0 {
		return nil
	}

	created, err := s.categories.Ensure(ctx, userID, slices.Collect(maps.Values(missing)))
	if err != nil {
		return err
	}

	for i, c := range categories {
		if c.ID != 0 {
			continue
		}

		// Вид мог не совпасть, только если такую категорию создали параллельно с импортом.
		got := created[c.Name]
		if got.Kind != c.Kind {
			return apperr.ErrDefaultCategoryKind
		}

		categories[i] = got
	}

	return nil
}

func (s *KaspiImportService) sendBatches(
	ctx context.Context,
	userID, accountID int64,
	ops []kaspifile.Operation,
	categories []categorymodel.Category,
	uncategorized []bool,
	jobs chan<- importJob,
) error {
	keys := kaspifile.Keys(accountID, ops)

	// В выписке новые операции сверху. Идём с конца, от старых к новым: у любых двух выписок
	// порядок вставки одинаковый, и одновременные импорты не блокируют друг друга намертво.
	for end := len(ops); end > 0; end -= s.batchSize {
		start := max(end-s.batchSize, 0)
		job := importJob{
			txs:           make([]transactionmodel.Transaction, 0, end-start),
			lines:         make([]int, 0, end-start),
			uncategorized: make([]bool, 0, end-start),
		}
		for i := end - 1; i >= start; i-- {
			kind, amount := kindAndAmount(ops[i].Amount)
			hash := keyHash(keys[i])
			job.txs = append(job.txs, transactionmodel.Transaction{
				UserID:         userID,
				AccountID:      accountID,
				CategoryID:     categories[i].ID,
				Kind:           kind,
				Amount:         amount,
				OccurredAt:     ops[i].OccurredAt,
				Description:    ops[i].Details,
				IdempotencyKey: &keys[i],
				RequestHash:    &hash,
			})
			job.lines = append(job.lines, ops[i].Row)
			job.uncategorized = append(job.uncategorized, uncategorized[i])
		}

		select {
		case jobs <- job:
		case <-ctx.Done():
			return ctx.Err()
		}
	}

	return nil
}

// keyHash это request_hash для операции из выписки. Категории и описания в нём нет намеренно:
// пользователь мог сменить категорию, и повтор должен остаться дублем, а не ошибкой.
func keyHash(key string) string {
	sum := sha256.Sum256([]byte(key))
	return hex.EncodeToString(sum[:])
}

// kindAndAmount: в базе сумма всегда положительная, направление хранит kind.
func kindAndAmount(signed int64) (string, int64) {
	if signed < 0 {
		return categorymodel.CategoryKindExpense, -signed
	}

	return categorymodel.CategoryKindIncome, signed
}

func toKaspiPreview(st kaspifile.Statement) model.KaspiPreview {
	out := model.KaspiPreview{
		TotalRows:  len(st.Operations) + st.Pending + len(st.Errors),
		Pending:    st.Pending,
		Failed:     len(st.Errors),
		Operations: make([]model.KaspiOperation, 0, len(st.Operations)),
	}

	for _, e := range st.Errors[:min(len(st.Errors), maxReportedErrors)] {
		out.Errors = append(out.Errors, newRowError(e.Row, e.Err))
	}

	if st.Totals != nil {
		out.Totals = &model.KaspiTotals{
			Expected: st.Totals.Expected,
			Actual:   st.Totals.Actual,
			Match:    st.Totals.Match,
		}
	}

	for _, op := range st.Operations {
		kind, amount := kindAndAmount(op.Amount)
		out.Operations = append(out.Operations, model.KaspiOperation{
			Row:         op.Row,
			OccurredAt:  op.OccurredAt,
			Kind:        kind,
			Amount:      amount,
			Type:        string(op.Type),
			Description: op.Details,
		})
	}

	return out
}
