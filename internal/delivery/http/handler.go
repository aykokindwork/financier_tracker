package http

import (
	"context"
	"net/http"
	"time"

	"github.com/aykokindwork/financier_tracker/internal/platform/httpx"
	"github.com/gin-gonic/gin"
)

type Pinger interface {
	PingContext(ctx context.Context) error
}

type Handler struct {
	DB         Pinger
	Auth       AuthService
	Accounts   AccountService
	Categories CategoryService
}

func Register(r *gin.Engine, h Handler) {
	r.GET("/healthz", healthz(h.DB))

	ah := &AuthHandler{svc: h.Auth}
	r.POST("/auth/register", ah.Register)
	r.POST("/auth/login", ah.Login)

	api := r.Group("/", httpx.Auth(h.Auth))

	acc := &AccountHandler{svc: h.Accounts}
	api.POST("/accounts", acc.Create)
	api.GET("/accounts", acc.List)
	api.GET("/accounts/:id", acc.Get)

	cat := &CategoryHandler{svc: h.Categories}
	api.POST("/categories", cat.Create)
	api.GET("/categories", cat.List)
}

func healthz(db Pinger) gin.HandlerFunc {
	return func(c *gin.Context) {
		ctx, cancel := context.WithTimeout(c.Request.Context(), 2*time.Second)
		defer cancel()
		if err := db.PingContext(ctx); err != nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"status": "unavailable"})
			return
		}
		c.JSON(http.StatusOK, gin.H{"status": "ok"})
	}
}
