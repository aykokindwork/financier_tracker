package delivery

import (
	"context"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/aykokindwork/financier_tracker/internal/features/budget/model"
	"github.com/aykokindwork/financier_tracker/internal/features/budget/schema"
	"github.com/aykokindwork/financier_tracker/internal/platform/web/httpx"
)

type BudgetService interface {
	Set(ctx context.Context, userID int64, b model.Budget) error
	Delete(ctx context.Context, userID, categoryID int64) error
	List(ctx context.Context, userID int64, month time.Time) ([]model.Status, error)
}

type BudgetHandler struct{ svc BudgetService }

func (h *BudgetHandler) Set(c *gin.Context) {
	id, ok := httpx.ParamID(c, "id")
	if !ok {
		return
	}

	var req schema.SetBudgetRequest
	if !httpx.BindJSON(c, &req) {
		return
	}

	b := model.Budget{CategoryID: id, Currency: req.Currency, Amount: req.Amount}
	if err := h.svc.Set(c.Request.Context(), httpx.UserID(c), b); err != nil {
		_ = c.Error(err)
		return
	}

	c.Status(http.StatusNoContent)
}

func (h *BudgetHandler) Delete(c *gin.Context) {
	id, ok := httpx.ParamID(c, "id")
	if !ok {
		return
	}

	if err := h.svc.Delete(c.Request.Context(), httpx.UserID(c), id); err != nil {
		_ = c.Error(err)
		return
	}

	c.Status(http.StatusNoContent)
}

func (h *BudgetHandler) List(c *gin.Context) {
	var q schema.ListBudgetsQuery
	if !httpx.BindQuery(c, &q) {
		return
	}

	list, err := h.svc.List(c.Request.Context(), httpx.UserID(c), q.Month)
	if err != nil {
		_ = c.Error(err)
		return
	}

	out := make([]schema.BudgetResponse, 0, len(list))
	for _, s := range list {
		out = append(out, schema.BudgetResponse{
			CategoryID: s.CategoryID,
			Category:   s.Category,
			Currency:   s.Currency,
			Limit:      s.Amount,
			Spent:      s.Spent,
			Left:       s.Left(),
			Exceeded:   s.Exceeded(),
		})
	}

	c.JSON(http.StatusOK, out)
}

func Register(r gin.IRoutes, svc BudgetService, alerts AlertService) {
	h := &BudgetHandler{svc: svc}
	r.PUT("/categories/:id/budget", h.Set)
	r.DELETE("/categories/:id/budget", h.Delete)
	r.GET("/budgets", h.List)

	ah := &AlertHandler{svc: alerts}
	r.GET("/budget-alerts", ah.List)
}
