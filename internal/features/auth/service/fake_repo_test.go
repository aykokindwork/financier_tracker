package service

import (
	"context"
	"strconv"
	"sync"
	"time"

	"github.com/aykokindwork/financier_tracker/internal/features/auth/model"
	"github.com/aykokindwork/financier_tracker/internal/platform/app/apperr"
)

type fakeUserRepo struct {
	mu     sync.Mutex
	users  map[string]model.User
	nextID int64

	sessions map[string]int64 // номер сессии -> пользователь
	err      error            // ответ проверки сессии

	deletes int // сколько раз вызвали DeleteUser

	resets []string // почты, для которых запросили сброс
}

func newFakeUserRepo() *fakeUserRepo {
	return &fakeUserRepo{users: map[string]model.User{}, sessions: map[string]int64{}}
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

func (f *fakeUserRepo) GetByID(_ context.Context, id int64) (model.User, error) {
	for _, u := range f.users {
		if u.ID == id {
			return u, nil
		}
	}

	return model.User{}, apperr.ErrNotFound
}

func (f *fakeUserRepo) CreateSession(_ context.Context, u model.User, _ []byte, _ time.Time) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.nextID++
	id := strconv.FormatInt(f.nextID, 10)
	f.sessions[id] = u.ID
	return id, nil
}

func (f *fakeUserRepo) SessionExists(_ context.Context, userID int64, id string) (bool, error) {
	return f.sessions[id] == userID, f.err
}

func (f *fakeUserRepo) DeleteSession(_ context.Context, id string) error {
	delete(f.sessions, id)
	return nil
}

func (f *fakeUserRepo) ChangePassword(_ context.Context, u model.User, newHash, keepID string) error {
	u.PasswordHash = newHash
	f.users[u.Email] = u
	for id, userID := range f.sessions {
		if userID == u.ID && id != keepID {
			delete(f.sessions, id)
		}
	}

	return nil
}

func (f *fakeUserRepo) DeleteUser(_ context.Context, u model.User) error {
	f.deletes++
	delete(f.users, u.Email)
	return nil
}

func (f *fakeUserRepo) RequestReset(_ context.Context, email string) error {
	if f.err != nil {
		return f.err
	}

	f.resets = append(f.resets, email)
	return nil
}

func (f *fakeUserRepo) FindReset(context.Context, []byte) (string, error) {
	return "", apperr.ErrResetInvalid
}

func (f *fakeUserRepo) ResetPassword(context.Context, []byte, string) error { return nil }

func (f *fakeUserRepo) RotateRefresh(context.Context, model.Rotation) (int64, error) {
	return 0, apperr.ErrUnauthorized
}
