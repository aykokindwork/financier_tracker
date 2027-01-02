package service

import (
	"context"

	"github.com/aykokindwork/financier_tracker/internal/features/auth/model"
)

// DeleteAccount удаляет аккаунт и все данные. Пароль спрашиваем, чтобы этого не сделали с украденным токеном.
func (s *AuthService) DeleteAccount(ctx context.Context, ip string, userID int64, password string) error {
	return s.withPassword(ctx, ip, userID, password, func(u model.User) error {
		return s.repo.DeleteUser(ctx, u)
	})
}
