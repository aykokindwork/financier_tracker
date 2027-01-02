package service

import (
	"context"
	"errors"
	"strings"
	"sync"
	"time"

	"github.com/aykokindwork/financier_tracker/internal/features/auth/model"
	"github.com/aykokindwork/financier_tracker/internal/platform/app/apperr"
	"golang.org/x/crypto/bcrypt"
)

type UserRepo interface {
	Create(ctx context.Context, u *model.User) error
	GetByEmail(ctx context.Context, email string) (model.User, error)
	GetByID(ctx context.Context, id int64) (model.User, error)
	CreateSession(ctx context.Context, u model.User, refreshHash []byte, expiresAt time.Time) (string, error)
	RotateRefresh(ctx context.Context, r model.Rotation) (userID int64, err error)
	SessionExists(ctx context.Context, userID int64, id string) (bool, error)
	DeleteSession(ctx context.Context, id string) error
	ChangePassword(ctx context.Context, u model.User, newHash, keepID string) error
	DeleteUser(ctx context.Context, u model.User) error
	RequestReset(ctx context.Context, email string) error
	FindReset(ctx context.Context, tokenHash []byte) (email string, err error)
	ResetPassword(ctx context.Context, tokenHash []byte, newHash string) error
}

type AuthService struct {
	repo   UserRepo
	secret []byte
	limit  attemptLimit // пароль

	resetLimit attemptLimit // письма

	accessTTL  time.Duration
	refreshTTL time.Duration // сколько сессия живёт без обновлений
}

func NewAuthService(repo UserRepo, secret string, accessTTL, refreshTTL time.Duration) *AuthService {
	return &AuthService{
		repo:   repo,
		secret: []byte(secret),
		limit:  newLoginLimit(),

		resetLimit: newResetLimit(),

		accessTTL:  accessTTL,
		refreshTTL: refreshTTL,
	}
}

func normalizeEmail(s string) string {
	return strings.ToLower(strings.TrimSpace(s))
}

// hashPassword: bcrypt не принимает больше 72 байт.
func hashPassword(password string) (string, error) {
	if len(password) > 72 {
		return "", apperr.ErrPasswordTooLong
	}

	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	return string(hash), err
}

func (s *AuthService) Register(ctx context.Context, email, password string) (model.User, error) {
	hash, err := hashPassword(password)
	if err != nil {
		return model.User{}, err
	}

	u := model.User{
		Email:        normalizeEmail(email),
		PasswordHash: hash,
	}
	if err := s.repo.Create(ctx, &u); err != nil {
		return model.User{}, err
	}

	return u, nil
}

// Login проверяет пароль и выдаёт токены. Когда попытки кончились, отказывает и при верном пароле.
func (s *AuthService) Login(ctx context.Context, ip, email, password string) (model.Tokens, error) {
	email = normalizeEmail(email)
	if err := s.limit.take(ip, email); err != nil {
		return model.Tokens{}, err
	}

	tokens, err := s.login(ctx, email, password)
	if errors.Is(err, apperr.ErrInvalidCredentials) {
		return model.Tokens{}, err
	}

	if err != nil {
		s.limit.giveBack(ip, email)
		return model.Tokens{}, err
	}

	s.limit.success(ip, email)
	return tokens, nil
}

func (s *AuthService) login(ctx context.Context, email, password string) (model.Tokens, error) {
	u, err := s.checkPassword(ctx, email, password)
	if err != nil {
		return model.Tokens{}, err
	}

	return s.openSession(ctx, u)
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
