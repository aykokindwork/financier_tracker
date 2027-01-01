package delivery

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/aykokindwork/financier_tracker/internal/features/transaction/model"
	"github.com/aykokindwork/financier_tracker/internal/features/transaction/schema"
	"github.com/aykokindwork/financier_tracker/internal/platform/web/httpx"
)

func (h *TransactionHandler) Duplicates(c *gin.Context) {
	var q schema.DuplicatesQuery
	if !httpx.BindQuery(c, &q) {
		return
	}

	if q.Limit == 0 {
		q.Limit = model.DefaultPageLimit
	}

	pairs, more, err := h.svc.Duplicates(c.Request.Context(), httpx.UserID(c), q.Limit)
	if err != nil {
		_ = c.Error(err)
		return
	}

	out := schema.DuplicatesResponse{Pairs: make([]schema.DuplicateResponse, 0, len(pairs)), More: more}
	for _, p := range pairs {
		out.Pairs = append(out.Pairs, schema.DuplicateResponse{First: toSourced(p.First), Second: toSourced(p.Second)})
	}

	c.JSON(http.StatusOK, out)
}

func toSourced(t model.SourcedTransaction) schema.SourcedTransactionResponse {
	return schema.SourcedTransactionResponse{TransactionResponse: toTransactionResponse(t.Transaction), Source: t.Source}
}

func (h *TransactionHandler) IgnoreDuplicate(c *gin.Context) {
	var req schema.IgnoreDuplicateRequest
	if !httpx.BindJSON(c, &req) {
		return
	}

	if err := h.svc.IgnoreDuplicate(c.Request.Context(), httpx.UserID(c), req.FirstID, req.SecondID); err != nil {
		_ = c.Error(err)
		return
	}

	c.Status(http.StatusNoContent)
}
