package delivery

import (
	"context"
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/aykokindwork/financier_tracker/internal/features/budget/model"
	"github.com/aykokindwork/financier_tracker/internal/features/budget/schema"
	"github.com/aykokindwork/financier_tracker/internal/platform/web/httpx"
)

type AlertService interface {
	List(ctx context.Context, userID int64) ([]model.Alert, error)
}

type AlertHandler struct{ svc AlertService }

func (h *AlertHandler) List(c *gin.Context) {
	list, err := h.svc.List(c.Request.Context(), httpx.UserID(c))
	if err != nil {
		_ = c.Error(err)
		return
	}

	out := make([]schema.AlertResponse, 0, len(list))
	for _, a := range list {
		out = append(out, schema.AlertResponse{
			CategoryID: a.CategoryID,
			Category:   a.Category,
			Month:      a.Month.Format("2006-01"),
			Currency:   a.Currency,
			Limit:      a.LimitAmount,
			Spent:      a.Spent,
			CreatedAt:  a.CreatedAt.UTC(),
		})
	}

	c.JSON(http.StatusOK, out)
}
