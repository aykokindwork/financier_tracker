package service

import (
	"context"

	"github.com/aykokindwork/financier_tracker/internal/model"
	"github.com/aykokindwork/financier_tracker/internal/platform/app/apperr"
)

type fakeUserRepo struct {
	users  map[string]model.User
	nextID int64
}

func newFakeUserRepo() *fakeUserRepo {
	return &fakeUserRepo{users: map[string]model.User{}}
}

func (f *fakeUserRepo) Create(_ context.Context, u *model.User) error {
	if _, ok := f.users[u.Email]; ok {
		return apperr.ErrAlreadyExists
	}

	f.nextID++
	u.ID = f.nextID
	f.users[u.Email] = *u
	return nil
}

func (f *fakeUserRepo) GetByEmail(_ context.Context, email string) (model.User, error) {
	u, ok := f.users[email]
	if !ok {
		return model.User{}, apperr.ErrNotFound
	}

	return u, nil
}

type fakeTxRepo struct {
	created    []model.Transaction
	lastFilter model.TransactionFilter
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

func (f *fakeTxRepo) ChangeCategory(
	context.Context, int64, int64, int64, *model.RuleKey,
) (model.Transaction, error) {
	return model.Transaction{}, apperr.ErrNotFound
}

// Эмулируют ownership-фильтр репозитория: чужое = ErrNotFound.
type fakeAccounts map[int64]model.Account

func (f fakeAccounts) GetByID(_ context.Context, userID, id int64) (model.Account, error) {
	a, ok := f[id]
	if !ok || a.UserID != userID {
		return model.Account{}, apperr.ErrNotFound
	}

	return a, nil
}

type fakeCategories map[int64]model.Category

func (f fakeCategories) GetByID(_ context.Context, userID, id int64) (model.Category, error) {
	c, ok := f[id]
	if !ok || c.UserID != userID {
		return model.Category{}, apperr.ErrNotFound
	}

	return c, nil
}
