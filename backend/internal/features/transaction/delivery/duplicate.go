package delivery

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/aykokindwork/financier_tracker/internal/features/transaction/model"
	"github.com/aykokindwork/financier_tracker/internal/features/transaction/schema"
	"github.com/aykokindwork/financier_tracker/internal/platform/web/httpx"
)

// Duplicates показывает похожие пары.
//
//	@Summary	Похожие операции
//	@Description	Одна покупка, записанная руками и загруженная из выписки, или два файла с общими датами. Новые первыми.
//	@ID	listDuplicates
//	@Tags	duplicates
//	@Produce	json
//	@Param	limit	query	int	false	"Сколько пар вернуть"	minimum(1)	maximum(200)	default(50)
//	@Success	200	{object}	schema.DuplicatesResponse
//	@Failure	400	{object}	httpx.ErrorResponse	"invalid_request"
//	@Security	Bearer
//	@Router	/transactions/duplicates [get]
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

// IgnoreDuplicate запоминает ответ «это разные».
//
//	@Summary	Это разные операции
//	@Description	Пара больше не появится. Если это дубль, удалите лишнюю операцию.
//	@ID	ignoreDuplicate
//	@Tags	duplicates
//	@Accept	json
//	@Produce	json
//	@Param	body	body	schema.IgnoreDuplicateRequest	true	"Номера операций пары"
//	@Success	204
//	@Failure	400	{object}	httpx.ErrorResponse	"invalid_request, not_duplicates"
//	@Failure	404	{object}	httpx.ErrorResponse	"not_found"
//	@Security	Bearer
//	@Router	/transactions/duplicates/ignore [post]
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
