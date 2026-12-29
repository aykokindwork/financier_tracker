package http

import (
	"context"
	"net/http"

	"github.com/aykokindwork/financier_tracker/internal/platform/web/httpx"
	"github.com/aykokindwork/financier_tracker/internal/schema"
	"github.com/gin-gonic/gin"
)

type RateProvider interface {
	Rate(ctx context.Context, from, to string) (string, error)
}

type RateHandler struct{ rates RateProvider }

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

	c.JSON(http.StatusOK, gin.H{
		"from": q.From,
		"to":   q.To,
		"rate": rate,
	})
}
