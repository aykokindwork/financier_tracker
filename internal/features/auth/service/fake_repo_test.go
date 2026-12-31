package service

import (
	"context"

	"github.com/aykokindwork/financier_tracker/internal/features/auth/model"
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
