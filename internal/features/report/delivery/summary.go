package delivery

import (
	"context"
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/aykokindwork/financier_tracker/internal/features/report/model"
	"github.com/aykokindwork/financier_tracker/internal/features/report/schema"
	"github.com/aykokindwork/financier_tracker/internal/platform/web/httpx"
)

type SummaryService interface {
	Summary(ctx context.Context, userID int64, q model.SummaryQuery) (model.Summary, error)
}

type SummaryHandler struct{ svc SummaryService }

func (h *SummaryHandler) Get(c *gin.Context) {
	var q schema.SummaryQuery
	if !httpx.BindQuery(c, &q) {
		return
	}

	s, err := h.svc.Summary(c.Request.Context(), httpx.UserID(c), model.SummaryQuery{
		From: q.Start, To: q.End, Currency: q.Currency, Rate: model.RateMode(q.Rate),
	})
	if err != nil {
		_ = c.Error(err)
		return
	}

	c.JSON(http.StatusOK, schema.NewSummaryResponse(q, s))
}
