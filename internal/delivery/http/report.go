package http

import (
	"context"
	"net/http"

	"github.com/aykokindwork/financier_tracker/internal/model"
	"github.com/aykokindwork/financier_tracker/internal/platform/httpx"
	"github.com/aykokindwork/financier_tracker/internal/schema"
	"github.com/gin-gonic/gin"
)

type ReportService interface {
	ByCategory(ctx context.Context, userID int64, f model.ReportFilter) ([]model.CategoryTotal, error)
}

type ReportHandler struct{ svc ReportService }

func (h *ReportHandler) ByCategory(c *gin.Context) {
	var q schema.ReportQuery
	if !httpx.BindQuery(c, &q) {
		return
	}
	rows, err := h.svc.ByCategory(c.Request.Context(), httpx.UserID(c), model.ReportFilter{From: q.From, To: q.To})
	if err != nil {
		_ = c.Error(err)
		return
	}
	out := make([]schema.CategoryTotalResponse, 0, len(rows))
	for _, r := range rows {
		out = append(out, schema.CategoryTotalResponse(r)) // поля совпадают
	}
	c.JSON(http.StatusOK, out)
}
