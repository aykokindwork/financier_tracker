// Package features это бизнес-функции приложения. Здесь собираются их маршруты.
package features

import (
	"context"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"

	accountdelivery "github.com/aykokindwork/financier_tracker/internal/features/account/delivery"
	authdelivery "github.com/aykokindwork/financier_tracker/internal/features/auth/delivery"
	budgetdelivery "github.com/aykokindwork/financier_tracker/internal/features/budget/delivery"
	categorydelivery "github.com/aykokindwork/financier_tracker/internal/features/category/delivery"
	importerdelivery "github.com/aykokindwork/financier_tracker/internal/features/importer/delivery"
	ratedelivery "github.com/aykokindwork/financier_tracker/internal/features/rate/delivery"
	reportdelivery "github.com/aykokindwork/financier_tracker/internal/features/report/delivery"
	transactiondelivery "github.com/aykokindwork/financier_tracker/internal/features/transaction/delivery"
	"github.com/aykokindwork/financier_tracker/internal/platform/web/httpx"
)

type Pinger interface {
	PingContext(ctx context.Context) error
}

// Handler это всё, что нужно маршрутам.
type Handler struct {
	DB             Pinger
	Auth           authdelivery.AuthService
	Accounts       accountdelivery.AccountService
	Categories     categorydelivery.CategoryService
	Budgets        budgetdelivery.BudgetService
	BudgetAlerts   budgetdelivery.AlertService
	Transactions   transactiondelivery.TransactionService
	ExportFiles    transactiondelivery.FileStore
	Import         importerdelivery.ImportService
	KaspiImport    importerdelivery.KaspiImportService
	ImportMaxBytes int64
	Reports        reportdelivery.ReportService
	Summary        reportdelivery.SummaryService
	Rates          ratedelivery.RateProvider
}

// Register собирает маршруты всех фич. Каждая фича описывает свои сама, в папке delivery.
// Комментарии с @ над обработчиками это описание API, из них собирается api/openapi.json: make openapi
//
//	@title						Financier Tracker API
//	@version					1.0
//	@description				Суммы в минимальных единицах валюты: 1250 это 12,50. Время в UTC.
//	@securityDefinitions.bearerauth	Bearer
func Register(r *gin.Engine, h Handler) {
	r.GET("/healthz", healthz(h.DB))
	authdelivery.Register(r, h.Auth)

	api := r.Group("/", httpx.Auth(h.Auth))
	authdelivery.RegisterPrivate(api, h.Auth)
	accountdelivery.Register(api, h.Accounts)
	categorydelivery.Register(api, h.Categories)
	budgetdelivery.Register(api, h.Budgets, h.BudgetAlerts)
	transactiondelivery.Register(api, h.Transactions, h.ExportFiles)
	importerdelivery.Register(api, h.Import, h.KaspiImport, h.ImportMaxBytes)
	reportdelivery.Register(api, h.Reports, h.Summary)
	ratedelivery.Register(api, h.Rates)
}

type healthResponse struct {
	Status string `json:"status" enums:"ok,unavailable"`
}

// healthz проверяет связь с базой.
//
//	@Summary	Работает ли сервис
//	@ID			health
//	@Tags		service
//	@Produce	json
//	@Success	200	{object}	healthResponse
//	@Failure	503	{object}	healthResponse	"нет связи с базой"
//	@Router		/healthz [get]
func healthz(db Pinger) gin.HandlerFunc {
	return func(c *gin.Context) {
		ctx, cancel := context.WithTimeout(c.Request.Context(), 2*time.Second)
		defer cancel()
		if err := db.PingContext(ctx); err != nil {
			c.JSON(http.StatusServiceUnavailable, healthResponse{"unavailable"})
			return
		}

		c.JSON(http.StatusOK, healthResponse{"ok"})
	}
}
