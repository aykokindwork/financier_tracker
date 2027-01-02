package service

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/require"
	"golang.org/x/crypto/bcrypt"

	"github.com/aykokindwork/financier_tracker/internal/features/auth/model"
	"github.com/aykokindwork/financier_tracker/internal/platform/app/apperr"
)

// newAnya это сервис с одним пользователем. Хеш дешёвый: bcrypt с обычной сложностью тянул бы тест долго.
func newAnya(t *testing.T) *AuthService {
	t.Helper()
	s, repo := newAuth()
	hash, err := bcrypt.GenerateFromPassword([]byte("password123"), bcrypt.MinCost)
	require.NoError(t, err)
	require.NoError(t, repo.Create(ctx, &model.User{Email: "anya@b.com", PasswordHash: string(hash)}))
	return s
}

func login(s *AuthService, ip, email, password string) error {
	_, err := s.Login(ctx, ip, email, password)
	return err
}

func TestLoginLimit_OneEmail(t *testing.T) {
	for _, email := range []string{"anya@b.com", "nobody@b.com"} { // по лимиту не видно, есть ли почта
		s := newAnya(t)
		for range 5 {
			require.ErrorIs(t, login(s, testIP, email, "wrong"), apperr.ErrInvalidCredentials)
		}

		require.ErrorIs(t, login(s, testIP, email, "wrong"), apperr.ErrTooManyAttempts)
		require.ErrorIs(t, login(s, testIP, " "+strings.ToUpper(email), "password123"), apperr.ErrTooManyAttempts) // и с верным паролем
		require.NoError(t, login(s, "198.51.100.7", "anya@b.com", "password123"))                                  // хозяйку с её адреса пускаем
	}
}

func TestLoginLimit_OneIPManyEmails(t *testing.T) {
	s := newAnya(t)
	for i := range 29 {
		require.ErrorIs(t, login(s, testIP, fmt.Sprintf("u%d@b.com", i), "wrong"), apperr.ErrInvalidCredentials)
	}

	require.NoError(t, login(s, testIP, "anya@b.com", "password123")) // вход в свой аккаунт счётчик адреса не сбрасывает
	require.ErrorIs(t, login(s, testIP, "x@b.com", "wrong"), apperr.ErrInvalidCredentials)
	require.ErrorIs(t, login(s, testIP, "y@b.com", "wrong"), apperr.ErrTooManyAttempts)
}

func TestLoginLimit_SuccessForgivesMistakes(t *testing.T) {
	s := newAnya(t)
	for range 10 { // ошибается и входит, и так много раз
		for range 2 {
			require.ErrorIs(t, login(s, testIP, "anya@b.com", "wrong"), apperr.ErrInvalidCredentials)
		}

		require.NoError(t, login(s, testIP, "anya@b.com", "password123"))
	}
}

func TestLoginLimit_Concurrent(t *testing.T) {
	s := newAnya(t)
	var checked atomic.Int32
	var wg sync.WaitGroup
	for range 100 {
		wg.Go(func() {
			if errors.Is(login(s, testIP, "anya@b.com", "wrong"), apperr.ErrInvalidCredentials) {
				checked.Add(1)
			}
		})
	}

	wg.Wait()
	require.EqualValues(t, 5, checked.Load())
}

type brokenRepo struct{ UserRepo }

func (brokenRepo) GetByEmail(context.Context, string) (model.User, error) {
	return model.User{}, apperr.ErrStorageUnavailable
}

// База лежала: Аня не виновата, попытки на месте.
func TestLoginLimit_OurErrorIsNotCounted(t *testing.T) {
	s := newAnya(t)
	good := s.repo
	s.repo = brokenRepo{}
	for range 50 {
		require.ErrorIs(t, login(s, testIP, "anya@b.com", "password123"), apperr.ErrStorageUnavailable)
	}

	s.repo = good
	require.NoError(t, login(s, testIP, "anya@b.com", "password123"))
}

func TestNetwork(t *testing.T) {
	for in, want := range map[string]string{
		"203.0.113.5":        "203.0.113.5",
		"::ffff:203.0.113.5": "::ffff:203.0.113.5",
		"2001:db8:1:2::1":    "2001:db8:1:2::/64",
		"2001:db8:1:2:a:b::": "2001:db8:1:2::/64",
		"2001:db8:1:3::1":    "2001:db8:1:3::/64",
		"":                   "",
	} {
		require.Equal(t, want, network(in))
	}
}
