package service

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/aykokindwork/financier_tracker/internal/features/auth/model"
	"github.com/aykokindwork/financier_tracker/internal/platform/app/apperr"
	"github.com/golang-jwt/jwt/v5"
	"golang.org/x/crypto/bcrypt"
)

type UserRepo interface {
	Create(ctx context.Context, u *model.User) error
	GetByEmail(ctx context.Context, email string) (model.User, error)
}

type AuthService struct {
	repo   UserRepo
	secret []byte
	ttl    time.Duration
	limit  loginLimit
}

func NewAuthService(repo UserRepo, secret string, ttl time.Duration) *AuthService {
	return &AuthService{
		repo:   repo,
		secret: []byte(secret),
		ttl:    ttl,
		limit:  newLoginLimit(),
	}
}

func normalizeEmail(s string) string {
	return strings.ToLower(strings.TrimSpace(s))
}

func (s *AuthService) Register(ctx context.Context, email, password string) (model.User, error) {
	if len(password) > 72 {
		return model.User{}, apperr.ErrPasswordTooLong
	}

	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return model.User{}, err
	}

	u := model.User{
		Email:        normalizeEmail(email),
		PasswordHash: string(hash),
	}
	if err := s.repo.Create(ctx, &u); err != nil {
		return model.User{}, err
	}

	return u, nil
}

// Login проверяет пароль и выдаёт токен. Когда попытки кончились, отказывает и при верном пароле.
func (s *AuthService) Login(ctx context.Context, ip, email, password string) (string, error) {
	email = normalizeEmail(email)
	if err := s.limit.take(ip, email); err != nil {
		return "", err
	}

	u, err := s.checkPassword(ctx, email, password)
	if errors.Is(err, apperr.ErrInvalidCredentials) {
		return "", err
	}

	if err != nil {
		s.limit.giveBack(ip, email)
		return "", err
	}

	s.limit.success(ip, email)
	return s.issueToken(u.ID)
}

// noUserHash проверяют, когда почты нет: без этого ответ пришёл бы мгновенно и выдал, что её нет.
var noUserHash = sync.OnceValues(func() ([]byte, error) {
	return bcrypt.GenerateFromPassword([]byte("no such user"), bcrypt.DefaultCost)
})

func (s *AuthService) checkPassword(ctx context.Context, email, password string) (model.User, error) {
	u, err := s.repo.GetByEmail(ctx, email)
	found := !errors.Is(err, apperr.ErrNotFound)
	if err != nil && found {
		return model.User{}, err
	}

	hash := []byte(u.PasswordHash)
	if !found {
		if hash, err = noUserHash(); err != nil {
			return model.User{}, err
		}
	}

	if err := bcrypt.CompareHashAndPassword(hash, []byte(password)); err != nil || !found {
		return model.User{}, apperr.ErrInvalidCredentials
	}

	return u, nil
}

func (s *AuthService) issueToken(userID int64) (string, error) {
	now := time.Now()
	claims := jwt.RegisteredClaims{
		Subject:   strconv.FormatInt(userID, 10),
		IssuedAt:  jwt.NewNumericDate(now),
		ExpiresAt: jwt.NewNumericDate(now.Add(s.ttl)),
	}
	return jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString(s.secret)
}

func (s *AuthService) ParseToken(token string) (int64, error) {
	claims := &jwt.RegisteredClaims{}
	t, err := jwt.ParseWithClaims(token, claims,
		func(*jwt.Token) (any, error) { return s.secret, nil },
		jwt.WithValidMethods([]string{"HS256"}),
	)
	if err != nil || !t.Valid {
		return 0, apperr.ErrInvalidCredentials
	}

	id, err := strconv.ParseInt(claims.Subject, 10, 64)
	if err != nil {
		return 0, apperr.ErrInvalidCredentials
	}

	return id, nil
}
