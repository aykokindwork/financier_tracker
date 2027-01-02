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

// Get считает итоги в одной валюте.
//
//	@Summary	Итоги в одной валюте
//	@Description	complete=false: для части сумм курса нет, они перечислены в unconverted.
//	@ID	reportSummary
//	@Tags	reports
//	@Produce	json
//	@Param	currency	query	string	true	"Валюта отчёта, например KZT"
//	@Param	month	query	string	false	"Месяц, например 2026-12. Или month, или обе даты"
//	@Param	from	query	string	false	"Первый день"	format(date)
//	@Param	to	query	string	false	"Последний день, период до года"	format(date)
//	@Param	rate	query	string	false	"historical: курс дня операции, current: последний курс"	Enums(historical, current)	default(historical)
//	@Success	200	{object}	schema.SummaryResponse
//	@Failure	400	{object}	httpx.ErrorResponse	"invalid_request, invalid_currency, invalid_rate_mode, period_required, invalid_day, invalid_period, period_too_long, report_too_large"
//	@Security	Bearer
//	@Router	/reports/summary [get]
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
