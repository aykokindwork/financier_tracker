package http

import (
	"context"
	"net/http"
	"time"

	"github.com/aykokindwork/financier_tracker/internal/platform/web/httpx"
	"github.com/gin-gonic/gin"
)

type Pinger interface {
	PingContext(ctx context.Context) error
}

type Handler struct {
	DB             Pinger
	Auth           AuthService
	Accounts       AccountService
	Categories     CategoryService
	Transactions   TransactionService
	Import         ImportService
	KaspiImport    KaspiImportService
	ImportMaxBytes int64
	Reports        ReportService
	Summary        SummaryService
	Rates          RateProvider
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

	tx := &TransactionHandler{svc: h.Transactions}
	api.POST("/transactions", tx.Create)
	api.GET("/transactions", tx.List)
	api.GET("/transactions/:id", tx.Get)
	api.PATCH("/transactions/:id", tx.ChangeCategory)

	imp := &ImportHandler{
		svc:      h.Import,
		maxBytes: h.ImportMaxBytes,
	}
	api.POST("/transactions/import", imp.Import)

	kaspi := &KaspiImportHandler{
		svc:      h.KaspiImport,
		maxBytes: h.ImportMaxBytes,
	}
	api.POST("/transactions/import/kaspi", kaspi.Import)

	rep := &ReportHandler{svc: h.Reports}
	api.GET("/reports/categories", rep.ByCategory)
	api.GET("/reports/monthly", rep.Monthly)

	sum := &SummaryHandler{svc: h.Summary}
	api.GET("/reports/summary", sum.Get)

	rh := &RateHandler{rates: h.Rates}
	api.GET("/rates", rh.Get)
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
