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

// ByCategory считает итоги по операциям.
//
//	@Summary	Итоги по категориям
//	@Description	Каждая валюта отдельно, переводы не входят.
//	@ID	reportByCategory
//	@Tags	reports
//	@Produce	json
//	@Param	from	query	string	false	"С этого дня (2026-12-01) или точного времени (RFC3339)"
//	@Param	to	query	string	false	"По этот день или точное время включительно. Дни по UTC"
//	@Success	200	{array}	schema.CategoryTotalResponse
//	@Failure	400	{object}	httpx.ErrorResponse	"invalid_request, invalid_period"
//	@Security	Bearer
//	@Router	/reports/categories [get]
func (h *ReportHandler) ByCategory(c *gin.Context) {
	var q schema.ReportQuery
	if !httpx.BindQuery(c, &q) {
		return
	}

	rows, err := h.svc.ByCategory(c.Request.Context(), httpx.UserID(c), model.ReportFilter{
		From: q.Start,
		To:   q.End,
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

// Monthly возвращает готовые итоги месяца.
//
//	@Summary	Итоги месяца
//	@Description	Посчитаны заранее: новая операция появляется здесь через мгновение после записи.
//	@ID	reportMonthly
//	@Tags	reports
//	@Produce	json
//	@Param	month	query	string	true	"Месяц, например 2026-12"
//	@Success	200	{array}	schema.CategoryTotalResponse
//	@Failure	400	{object}	httpx.ErrorResponse	"invalid_request"
//	@Security	Bearer
//	@Router	/reports/monthly [get]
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
