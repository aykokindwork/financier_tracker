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
	Login(ctx context.Context, ip, email, password string) (string, error)
	ParseToken(token string) (int64, error)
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

	token, err := h.svc.Login(c.Request.Context(), c.ClientIP(), req.Email, req.Password)
	if err != nil {
		_ = c.Error(err)
		return
	}

	c.JSON(http.StatusOK, schema.TokenResponse{AccessToken: token})
}

// Register подключает маршруты, доступные без токена.
func Register(r gin.IRoutes, svc AuthService) {
	h := &AuthHandler{svc: svc}
	r.POST("/auth/register", h.Register)
	r.POST("/auth/login", h.Login)
}
