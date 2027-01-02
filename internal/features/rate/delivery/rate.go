package delivery

import (
	"context"
	"net/http"

	"github.com/aykokindwork/financier_tracker/internal/features/rate/schema"
	"github.com/aykokindwork/financier_tracker/internal/platform/web/httpx"
	"github.com/gin-gonic/gin"
)

type RateProvider interface {
	Rate(ctx context.Context, from, to string) (string, error)
}

type RateHandler struct{ rates RateProvider }

// Get возвращает текущий курс.
//
//	@Summary	Курс валюты
//	@ID	getRate
//	@Tags	rates
//	@Produce	json
//	@Param	from	query	string	true	"Из валюты, например USD"
//	@Param	to	query	string	true	"В валюту, например KZT"
//	@Success	200	{object}	schema.RateResponse
//	@Failure	400	{object}	httpx.ErrorResponse	"invalid_rate_query"
//	@Failure	404	{object}	httpx.ErrorResponse	"rate_unknown_currency"
//	@Failure	503	{object}	httpx.ErrorResponse	"rate_unavailable"
//	@Security	Bearer
//	@Router	/rates [get]
func (h *RateHandler) Get(c *gin.Context) {
	var q schema.RateQuery
	if !httpx.BindQuery(c, &q) {
		return
	}

	rate, err := h.rates.Rate(c.Request.Context(), q.From, q.To)
	if err != nil {
		_ = c.Error(err)
		return
	}

	c.JSON(http.StatusOK, schema.RateResponse{From: q.From, To: q.To, Rate: rate})
}

func Register(r gin.IRoutes, rates RateProvider) {
	h := &RateHandler{rates: rates}
	r.GET("/rates", h.Get)
}
