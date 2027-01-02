package service

import (
	"context"

	accountmodel "github.com/aykokindwork/financier_tracker/internal/features/account/model"
	categorymodel "github.com/aykokindwork/financier_tracker/internal/features/category/model"
	"github.com/aykokindwork/financier_tracker/internal/features/transaction/model"
	"github.com/aykokindwork/financier_tracker/internal/platform/app/apperr"
)

var ctx = context.Background()

type fakeTxRepo struct {
	TransactionRepo // методы, которые этим тестам не нужны

	created    []model.Transaction
	lastFilter model.TransactionFilter
	lastPatch  model.TransactionPatch
}

func (f *fakeTxRepo) CreateIdempotent(
	_ context.Context,
	t *model.Transaction,
) (model.Transaction, bool, error) {
	for _, e := range f.created {
		if e.UserID == t.UserID && e.IdempotencyKey != nil && t.IdempotencyKey != nil &&
			*e.IdempotencyKey == *t.IdempotencyKey {
			return e, false, nil
		}
	}

	t.ID = int64(len(f.created) + 1)
	f.created = append(f.created, *t)
	return *t, true, nil
}

func (f *fakeTxRepo) GetByID(context.Context, int64, int64) (model.Transaction, error) {
	return model.Transaction{}, apperr.ErrNotFound
}

func (f *fakeTxRepo) List(
	_ context.Context,
	_ int64,
	fl model.TransactionFilter,
) ([]model.Transaction, error) {
	f.lastFilter = fl
	return nil, nil
}

func (f *fakeTxRepo) Update(
	_ context.Context, _, _ int64, p model.TransactionPatch, _ *categorymodel.RuleKey,
) (model.Transaction, error) {
	f.lastPatch = p
	return model.Transaction{}, nil
}

func (f *fakeTxRepo) Delete(context.Context, int64, int64) error { return nil }

// Эмулируют ownership-фильтр репозитория: чужое = ErrNotFound.
type fakeAccounts map[int64]accountmodel.Account

func (f fakeAccounts) GetByID(_ context.Context, userID, id int64) (accountmodel.Account, error) {
	a, ok := f[id]
	if !ok || a.UserID != userID {
		return accountmodel.Account{}, apperr.ErrNotFound
	}

	return a, nil
}

func (f fakeCategories) Ensure(
	_ context.Context, _ int64, want []categorymodel.Category,
) (map[string]categorymodel.Category, error) {
	return map[string]categorymodel.Category{want[0].Name: want[0]}, nil
}

type fakeCategories map[int64]categorymodel.Category

func (f fakeCategories) GetByID(_ context.Context, userID, id int64) (categorymodel.Category, error) {
	c, ok := f[id]
	if !ok || c.UserID != userID {
		return categorymodel.Category{}, apperr.ErrNotFound
	}

	return c, nil
}

func (f *fakeTxRepo) Export(context.Context, int64, model.Period, func(model.ExportRow) error) error {
	return nil
}

func (f *fakeTxRepo) HasOtherCurrency(context.Context, int64, string) (bool, error) {
	return false, nil
}
