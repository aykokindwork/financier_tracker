package schema

import (
	"strings"
	"time"

	"github.com/aykokindwork/financier_tracker/internal/platform/app/apperr"
)

type RegisterRequest struct {
	Email    string `json:"email"    binding:"required,email"`
	Password string `json:"password" binding:"required,min=8"`
}

func (r *RegisterRequest) Validate() error {
	r.Email = strings.TrimSpace(r.Email)
	if r.Email == "" || r.Password == "" {
		return apperr.ErrInvalidName
	}

	return nil
}

type LoginRequest struct {
	Email    string `json:"email"    binding:"required,email"`
	Password string `json:"password" binding:"required"`
}

func (r *LoginRequest) Validate() error {
	r.Email = strings.TrimSpace(r.Email)
	if r.Email == "" || r.Password == "" {
		return apperr.ErrInvalidName
	}

	return nil
}

type ChangePasswordRequest struct {
	CurrentPassword string `json:"current_password" binding:"required"`
	NewPassword     string `json:"new_password"     binding:"required,min=8"`
}

func (r *ChangePasswordRequest) Validate() error { return nil }

type DeleteAccountRequest struct {
	Password string `json:"password" binding:"required"`
}

func (r *DeleteAccountRequest) Validate() error { return nil }

type ForgotPasswordRequest struct {
	Email string `json:"email" binding:"required,email"`
}

func (r *ForgotPasswordRequest) Validate() error { return nil }

type ResetPasswordRequest struct {
	Token       string `json:"token"        binding:"required,max=100"`
	NewPassword string `json:"new_password" binding:"required,min=8"`
}

func (r *ResetPasswordRequest) Validate() error { return nil }

type UserResponse struct {
	ID        int64     `json:"id"`
	Email     string    `json:"email"`
	CreatedAt time.Time `json:"created_at"`
}

type RefreshRequest struct {
	RefreshToken string `json:"refresh_token" binding:"required,max=1000"`
}

func (r *RefreshRequest) Validate() error { return nil }

type TokenResponse struct {
	AccessToken  string `json:"access_token"`
	RefreshToken string `json:"refresh_token"`
}
