package service

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/aykokindwork/financier_tracker/internal/platform/app/apperr"
	"github.com/golang-jwt/jwt/v5"
	"github.com/stretchr/testify/require"
	"golang.org/x/crypto/bcrypt"
)

const (
	testSecret = "test-secret-1234567890"
	testIP     = "203.0.113.5"
)

var ctx = context.Background()

func newAuth() (*AuthService, *fakeUserRepo) {
	repo := newFakeUserRepo()
	return NewAuthService(repo, testSecret, time.Hour, 24*time.Hour), repo
}

func TestRegister_NormalizesEmailAndHashesPassword(t *testing.T) {
	s, _ := newAuth()

	u, err := s.Register(ctx, "  A@B.com ", "password123")

	require.NoError(t, err)
	require.Equal(t, "a@b.com", u.Email)
	require.NotEqual(t, "password123", u.PasswordHash)
	require.NoError(t, bcrypt.CompareHashAndPassword([]byte(u.PasswordHash), []byte("password123")))
}

func TestRegister_DuplicateEmailIsCaseInsensitive(t *testing.T) {
	s, _ := newAuth()
	_, err := s.Register(ctx, "a@b.com", "password123")
	require.NoError(t, err)

	_, err = s.Register(ctx, "A@B.COM", "password123")

	require.ErrorIs(t, err, apperr.ErrAlreadyExists)
}

func TestRegister_PasswordLimitIsInBytes(t *testing.T) {
	s, _ := newAuth()

	cases := map[string]string{
		"73 ascii bytes":     strings.Repeat("a", 73),
		"19 emoji, 76 bytes": strings.Repeat("😀", 19),
	}
	for name, pass := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := s.Register(ctx, "a@b.com", pass)
			require.ErrorIs(t, err, apperr.ErrPasswordTooLong)
		})
	}

	_, err := s.Register(ctx, "ok@b.com", strings.Repeat("a", 72))
	require.NoError(t, err)
}

func TestLogin_FailuresAreIndistinguishable(t *testing.T) {
	s, _ := newAuth()
	_, err := s.Register(ctx, "a@b.com", "password123")
	require.NoError(t, err)

	_, errWrongPass := s.Login(ctx, testIP, "a@b.com", "wrong-password")
	_, errNoUser := s.Login(ctx, testIP, "nobody@b.com", "password123")

	require.ErrorIs(t, errWrongPass, apperr.ErrInvalidCredentials)
	require.ErrorIs(t, errNoUser, apperr.ErrInvalidCredentials)
}

func TestToken_RoundTrip(t *testing.T) {
	s, _ := newAuth()
	u, err := s.Register(ctx, "a@b.com", "password123")
	require.NoError(t, err)

	tokens, err := s.Login(ctx, testIP, " A@b.com", "password123") // email нормализуется и при входе
	require.NoError(t, err)

	id, session, err := s.Authenticate(ctx, tokens.Access)
	require.NoError(t, err)
	require.Equal(t, u.ID, id)
	require.NotEmpty(t, session)
}

func TestAuthenticate_RejectsBadTokens(t *testing.T) {
	s, repo := newAuth()
	_, err := s.Register(ctx, "a@b.com", "password123")
	require.NoError(t, err)
	good, err := s.Login(ctx, testIP, "a@b.com", "password123")
	require.NoError(t, err)

	other := NewAuthService(repo, "another-secret-0987654321", time.Hour, 24*time.Hour)
	expired := NewAuthService(repo, testSecret, -time.Minute, 24*time.Hour)
	expiredToken, err := expired.Login(ctx, testIP, "a@b.com", "password123")
	require.NoError(t, err)

	noneToken, err := jwt.NewWithClaims(jwt.SigningMethodNone, jwt.RegisteredClaims{
		Subject:   "1",
		ExpiresAt: jwt.NewNumericDate(time.Now().Add(time.Hour)),
	}).SignedString(jwt.UnsafeAllowNoneSignatureType)
	require.NoError(t, err)

	// Токен, выданный до появления сессий: подпись и срок верны, номера нет.
	noSession, err := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.RegisteredClaims{
		Subject:   "1",
		ExpiresAt: jwt.NewNumericDate(time.Now().Add(time.Hour)),
	}).SignedString([]byte(testSecret))
	require.NoError(t, err)

	cases := map[string]struct {
		parser *AuthService
		token  string
	}{
		"garbage":          {s, "garbage"},
		"empty":            {s, ""},
		"wrong secret":     {other, good.Access},
		"expired":          {s, expiredToken.Access},
		"alg none":         {s, noneToken},
		"no session":       {s, noSession},
		"tampered payload": {s, good.Access[:len(good.Access)-3] + "xyz"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			_, _, err := tc.parser.Authenticate(ctx, tc.token)
			require.ErrorIs(t, err, apperr.ErrUnauthorized)
		})
	}
}
