package service

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/aykokindwork/financier_tracker/internal/platform/app/apperr"
)

// База лежит: это не повод выкидывать человека из аккаунта.
func TestAuthenticate_StorageErrorIsNotUnauthorized(t *testing.T) {
	s := newAnya(t)
	tokens, err := s.Login(ctx, testIP, "anya@b.com", "password123")
	require.NoError(t, err)

	s.repo.(*fakeUserRepo).err = apperr.ErrStorageUnavailable
	_, _, err = s.Authenticate(ctx, tokens.Access)
	require.ErrorIs(t, err, apperr.ErrStorageUnavailable)
}

// Попытки угадать старый пароль общие со входом.
func TestChangePassword_Limit(t *testing.T) {
	s := newAnya(t)
	change := func(current, next string) error {
		return s.ChangePassword(ctx, testIP, 1, "session", current, next)
	}

	for range 10 { // верный старый пароль и плохой новый попыток не тратят
		require.ErrorIs(t, change("password123", string(make([]byte, 73))), apperr.ErrPasswordTooLong)
	}

	for range 5 {
		require.ErrorIs(t, change("wrong", "new-password"), apperr.ErrWrongPassword)
	}

	require.ErrorIs(t, change("password123", "new-password"), apperr.ErrTooManyAttempts)
	require.ErrorIs(t, login(s, testIP, "anya@b.com", "password123"), apperr.ErrTooManyAttempts)
}

func TestDeleteAccount_WrongPassword(t *testing.T) {
	s := newAnya(t)
	for range 5 {
		require.ErrorIs(t, s.DeleteAccount(ctx, testIP, 1, "wrong"), apperr.ErrWrongPassword)
	}

	require.ErrorIs(t, s.DeleteAccount(ctx, testIP, 1, "password123"), apperr.ErrTooManyAttempts)
	require.Zero(t, s.repo.(*fakeUserRepo).deletes)
}
