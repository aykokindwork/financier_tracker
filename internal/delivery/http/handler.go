package http

import (
	"context"
	"net/http"
	"time"

	"github.com/aykokindwork/financier_tracker/internal/platform/httpx"
	"github.com/gin-gonic/gin"
)

// Pinger объявлен тут, где используется; *sql.DB его удовлетворяет.
type Pinger interface {
	PingContext(ctx context.Context) error
}

func NewRouter(db Pinger, auth AuthService) *gin.Engine {
	r := gin.New()
	r.Use(gin.Recovery(), gin.Logger())
	r.GET("/healthz", healthz(db))

	ah := &AuthHandler{svc: auth}
	r.POST("/auth/register", ah.Register)
	r.POST("/auth/login", ah.Login)

	api := r.Group("/", AuthMiddleware(auth))
	api.GET("/me", func(c *gin.Context) { // временный, для проверки middleware
		c.JSON(http.StatusOK, gin.H{"user_id": UserID(c)})
	})
	return r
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

func Register(r *gin.Engine, db Pinger, auth AuthService) {
	r.GET("/healthz", healthz(db))

	ah := &AuthHandler{svc: auth}
	r.POST("/auth/register", ah.Register)
	r.POST("/auth/login", ah.Login)

	api := r.Group("/", httpx.Auth(auth))
	api.GET("/me", func(c *gin.Context) { // временный
		c.JSON(http.StatusOK, gin.H{"user_id": httpx.UserID(c)})
	})
}
