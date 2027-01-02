package service

import (
	"context"
	"errors"
	"strconv"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"golang.org/x/crypto/bcrypt"

	"github.com/aykokindwork/financier_tracker/internal/features/auth/model"
	"github.com/aykokindwork/financier_tracker/internal/platform/app/apperr"
)

// openSession записывает вход в базу и выдаёт токены с номером сессии.
func (s *AuthService) openSession(ctx context.Context, u model.User) (model.Tokens, error) {
	now := time.Now()
	secret := newRefreshSecret()
	id, err := s.repo.CreateSession(ctx, u, hashRefreshSecret(secret), now.Add(s.refreshTTL))
	if err != nil {
		return model.Tokens{}, err
	}

	return s.tokens(u.ID, id, secret, now)
}

func (s *AuthService) tokens(userID int64, sessionID, refreshSecret string, now time.Time) (model.Tokens, error) {
	claims := jwt.RegisteredClaims{
		ID:        sessionID,
		Subject:   strconv.FormatInt(userID, 10),
		IssuedAt:  jwt.NewNumericDate(now),
		ExpiresAt: jwt.NewNumericDate(now.Add(s.accessTTL)),
	}
	access, err := jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString(s.secret)
	return model.Tokens{Access: access, Refresh: sessionID + "." + refreshSecret, RefreshTTL: s.refreshTTL}, err
}

// Authenticate проверяет подпись и срок токена, потом что сессию не закрыли.
// Любая другая ошибка, кроме ErrUnauthorized, значит, что проверить не удалось.
func (s *AuthService) Authenticate(ctx context.Context, token string) (userID int64, sessionID string, err error) {
	claims := &jwt.RegisteredClaims{}
	t, err := jwt.ParseWithClaims(token, claims,
		func(*jwt.Token) (any, error) { return s.secret, nil },
		jwt.WithValidMethods([]string{"HS256"}),
	)
	if err != nil || !t.Valid || claims.ID == "" {
		return 0, "", apperr.ErrUnauthorized
	}

	userID, err = strconv.ParseInt(claims.Subject, 10, 64)
	if err != nil {
		return 0, "", apperr.ErrUnauthorized
	}

	ok, err := s.repo.SessionExists(ctx, userID, claims.ID)
	if err != nil {
		return 0, "", err
	}

	if !ok {
		return 0, "", apperr.ErrUnauthorized
	}

	return userID, claims.ID, nil
}

// Logout закрывает одну сессию, на других устройствах вход остаётся.
func (s *AuthService) Logout(ctx context.Context, sessionID string) error {
	return s.repo.DeleteSession(ctx, sessionID)
}

// ChangePassword оставляет открытой только текущую сессию.
func (s *AuthService) ChangePassword(
	ctx context.Context,
	ip string,
	userID int64,
	sessionID, current, next string,
) error {
	return s.withPassword(ctx, ip, userID, current, func(u model.User) error {
		hash, err := hashPassword(next)
		if err != nil {
			return err
		}

		return s.repo.ChangePassword(ctx, u, hash, sessionID)
	})
}

// withPassword выполняет действие, если пароль верный. Угадывать его нельзя: попытки общие со входом.
func (s *AuthService) withPassword(
	ctx context.Context,
	ip string,
	userID int64,
	password string,
	action func(u model.User) error,
) error {
	u, err := s.repo.GetByID(ctx, userID)
	if err != nil {
		return err
	}

	if err := s.limit.take(ip, u.Email); err != nil {
		return err
	}

	if bcrypt.CompareHashAndPassword([]byte(u.PasswordHash), []byte(password)) != nil {
		return apperr.ErrWrongPassword
	}

	err = action(u)
	switch {
	case err == nil:
		s.limit.success(ip, u.Email)
	case !errors.Is(err, apperr.ErrWrongPassword): // пароль был верным, попытка не считается
		s.limit.giveBack(ip, u.Email)
	}

	return err
}
