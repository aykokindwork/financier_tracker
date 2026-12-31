package delivery

import (
	"context"
	"net/http"
	"time"

	"github.com/aykokindwork/financier_tracker/internal/features/report/model"
	"github.com/aykokindwork/financier_tracker/internal/features/report/schema"
	"github.com/aykokindwork/financier_tracker/internal/platform/web/httpx"
	"github.com/gin-gonic/gin"
)

type ReportService interface {
	ByCategory(ctx context.Context, userID int64, f model.ReportFilter) ([]model.CategoryTotal, error)
	Monthly(ctx context.Context, userID int64, month time.Time) ([]model.CategoryTotal, error)
}

type ReportHandler struct {
	svc ReportService
}

func (h *ReportHandler) ByCategory(c *gin.Context) {
	var q schema.ReportQuery
	if !httpx.BindQuery(c, &q) {
		return
	}

	rows, err := h.svc.ByCategory(c.Request.Context(), httpx.UserID(c), model.ReportFilter{
		From: q.From,
		To:   q.To,
	})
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

func (h *ReportHandler) Monthly(c *gin.Context) {
	var q schema.MonthlyReportQuery
	if !httpx.BindQuery(c, &q) {
		return
	}

	rows, err := h.svc.Monthly(c.Request.Context(), httpx.UserID(c), q.Month)
	if err != nil {
		_ = c.Error(err)
		return
	}

	out := make([]schema.CategoryTotalResponse, 0, len(rows))
	for _, r := range rows {
		out = append(out, schema.CategoryTotalResponse(r))
	}

	c.JSON(http.StatusOK, out)
}

func Register(r gin.IRoutes, reports ReportService, summary SummaryService) {
	rh := &ReportHandler{svc: reports}
	r.GET("/reports/categories", rh.ByCategory)
	r.GET("/reports/monthly", rh.Monthly)

	sh := &SummaryHandler{svc: summary}
	r.GET("/reports/summary", sh.Get)
}
