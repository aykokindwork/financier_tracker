package service

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/aykokindwork/financier_tracker/internal/platform/app/apperr"
)

// По ответам не понять, есть ли почта, а с разных адресов не завалить её письмами.
func TestForgotPassword_Limit(t *testing.T) {
	for _, email := range []string{"anya@b.com", "nobody@b.com"} {
		s := newAnya(t)
		for _, ip := range []string{"203.0.113.1", "203.0.113.2", "203.0.113.3"} {
			require.NoError(t, s.ForgotPassword(ctx, ip, " "+email))
		}

		require.ErrorIs(t, s.ForgotPassword(ctx, "203.0.113.4", email), apperr.ErrTooManyAttempts)
		require.NoError(t, s.ForgotPassword(ctx, "203.0.113.4", "other@b.com"))
		require.Equal(t, []string{email, email, email, "other@b.com"}, s.repo.(*fakeUserRepo).resets)
		require.NoError(t, login(s, testIP, "anya@b.com", "password123")) // счётчик входа отдельный
	}
}

func TestForgotPassword_OurErrorIsNotCounted(t *testing.T) {
	s := newAnya(t)
	repo := s.repo.(*fakeUserRepo)
	repo.err = apperr.ErrStorageUnavailable
	for range 50 {
		require.ErrorIs(t, s.ForgotPassword(ctx, testIP, "anya@b.com"), apperr.ErrStorageUnavailable)
	}

	repo.err = nil
	require.NoError(t, s.ForgotPassword(ctx, testIP, "anya@b.com"))
}
