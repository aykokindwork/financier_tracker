package delivery

import (
	"context"
	"net/http"

	"github.com/aykokindwork/financier_tracker/internal/features/auth/model"
	"github.com/aykokindwork/financier_tracker/internal/features/auth/schema"
	"github.com/aykokindwork/financier_tracker/internal/platform/web/httpx"
	"github.com/gin-gonic/gin"
)

type AuthService interface {
	Register(ctx context.Context, email, password string) (model.User, error)
	Login(ctx context.Context, ip, email, password string) (model.Tokens, error)
	Refresh(ctx context.Context, token string) (model.Tokens, error)
	Authenticate(ctx context.Context, token string) (userID int64, sessionID string, err error)
	Logout(ctx context.Context, sessionID string) error
	ChangePassword(ctx context.Context, ip string, userID int64, sessionID, current, next string) error
	DeleteAccount(ctx context.Context, ip string, userID int64, password string) error
	ForgotPassword(ctx context.Context, ip, email string) error
	ResetPassword(ctx context.Context, ip, token, password string) error
}

type AuthHandler struct{ svc AuthService }

func (h *AuthHandler) Register(c *gin.Context) {
	var req schema.RegisterRequest
	if !httpx.BindJSON(c, &req) {
		return
	}

	u, err := h.svc.Register(c.Request.Context(), req.Email, req.Password)
	if err != nil {
		_ = c.Error(err)
		return
	}

	c.JSON(http.StatusCreated, schema.UserResponse{
		ID:        u.ID,
		Email:     u.Email,
		CreatedAt: u.CreatedAt,
	})
}

func (h *AuthHandler) Login(c *gin.Context) {
	var req schema.LoginRequest
	if !httpx.BindJSON(c, &req) {
		return
	}

	tokens, err := h.svc.Login(c.Request.Context(), c.ClientIP(), req.Email, req.Password)
	if err != nil {
		_ = c.Error(err)
		return
	}

	sendTokens(c, tokens)
}

func (h *AuthHandler) Refresh(c *gin.Context) {
	var req schema.RefreshRequest
	if !httpx.BindJSON(c, &req) {
		return
	}

	tokens, err := h.svc.Refresh(c.Request.Context(), req.RefreshToken)
	if err != nil {
		_ = c.Error(err)
		return
	}

	sendTokens(c, tokens)
}

func sendTokens(c *gin.Context, t model.Tokens) {
	c.Header("Cache-Control", "no-store") // токены не должны остаться в кэше браузера или прокси
	c.JSON(http.StatusOK, schema.TokenResponse{AccessToken: t.Access, RefreshToken: t.Refresh})
}

func (h *AuthHandler) Logout(c *gin.Context) {
	if err := h.svc.Logout(c.Request.Context(), httpx.SessionID(c)); err != nil {
		_ = c.Error(err)
		return
	}

	c.Status(http.StatusNoContent)
}

func (h *AuthHandler) ChangePassword(c *gin.Context) {
	var req schema.ChangePasswordRequest
	if !httpx.BindJSON(c, &req) {
		return
	}

	err := h.svc.ChangePassword(c.Request.Context(), c.ClientIP(), httpx.UserID(c), httpx.SessionID(c),
		req.CurrentPassword, req.NewPassword)
	if err != nil {
		_ = c.Error(err)
		return
	}

	c.Status(http.StatusNoContent)
}

func (h *AuthHandler) DeleteAccount(c *gin.Context) {
	var req schema.DeleteAccountRequest
	if !httpx.BindJSON(c, &req) {
		return
	}

	if err := h.svc.DeleteAccount(c.Request.Context(), c.ClientIP(), httpx.UserID(c), req.Password); err != nil {
		_ = c.Error(err)
		return
	}

	c.Status(http.StatusNoContent)
}

func (h *AuthHandler) ForgotPassword(c *gin.Context) {
	var req schema.ForgotPasswordRequest
	if !httpx.BindJSON(c, &req) {
		return
	}

	if err := h.svc.ForgotPassword(c.Request.Context(), c.ClientIP(), req.Email); err != nil {
		_ = c.Error(err)
		return
	}

	c.Status(http.StatusNoContent)
}

func (h *AuthHandler) ResetPassword(c *gin.Context) {
	var req schema.ResetPasswordRequest
	if !httpx.BindJSON(c, &req) {
		return
	}

	if err := h.svc.ResetPassword(c.Request.Context(), c.ClientIP(), req.Token, req.NewPassword); err != nil {
		_ = c.Error(err)
		return
	}

	c.Status(http.StatusNoContent)
}

// Register подключает маршруты, доступные без токена.
func Register(r gin.IRoutes, svc AuthService) {
	h := &AuthHandler{svc: svc}
	r.POST("/auth/register", h.Register)
	r.POST("/auth/login", h.Login)
	r.POST("/auth/refresh", h.Refresh) // без access-токена: он к этому времени истёк
	r.POST("/auth/forgot-password", h.ForgotPassword)
	r.POST("/auth/reset-password", h.ResetPassword)
}

// RegisterPrivate подключает маршруты, которым нужен токен.
func RegisterPrivate(r gin.IRoutes, svc AuthService) {
	h := &AuthHandler{svc: svc}
	r.POST("/auth/logout", h.Logout)
	r.POST("/auth/password", h.ChangePassword)
	r.POST("/auth/delete-account", h.DeleteAccount) // не DELETE: ему нужно тело, а часть прокси его отбрасывает
}
