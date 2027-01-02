package delivery

import (
	"context"
	"io"
	"net/http"

	"github.com/aykokindwork/financier_tracker/internal/features/transaction/model"
	"github.com/aykokindwork/financier_tracker/internal/features/transaction/schema"
	"github.com/aykokindwork/financier_tracker/internal/platform/web/httpx"
	"github.com/gin-gonic/gin"
)

type TransactionService interface {
	Create(ctx context.Context, userID int64, key string, t model.Transaction) (model.Transaction, bool, error)
	CreateTransfer(ctx context.Context, userID int64, key string, t model.Transaction) (model.Transaction, bool, error)
	Get(ctx context.Context, userID, id int64) (model.Transaction, error)
	List(ctx context.Context, userID int64, f model.TransactionFilter) ([]model.Transaction, error)
	Update(ctx context.Context, userID, id int64, p model.TransactionPatch, remember bool) (model.Transaction, error)
	Delete(ctx context.Context, userID, id int64) error
	Export(ctx context.Context, userID int64, q model.ExportQuery) (write func(io.Writer) error, err error)
	Duplicates(ctx context.Context, userID int64, limit int) (pairs []model.Duplicate, more bool, err error)
	IgnoreDuplicate(ctx context.Context, userID, a, b int64) error
}

type TransactionHandler struct {
	svc   TransactionService
	files FileStore
}

func toTransactionResponse(t model.Transaction) schema.TransactionResponse {
	return schema.TransactionResponse{
		ID:          t.ID,
		AccountID:   t.AccountID,
		CategoryID:  t.CategoryID,
		Kind:        t.Kind,
		Amount:      t.Amount,
		OccurredAt:  t.OccurredAt.UTC(),
		Description: t.Description,
		CreatedAt:   t.CreatedAt.UTC(),

		TransferAccountID: t.TransferAccountID,
	}
}

// Create создаёт операцию.
//
//	@Summary	Записать доход или расход
//	@Description	Доход это или расход, решает категория.
//	@ID	createTransaction
//	@Tags	transactions
//	@Accept	json
//	@Produce	json
//	@Param	Idempotency-Key	header	string	true	"Любая уникальная строка. Повтор с тем же ключом не создаст вторую запись"	maxlength(255)
//	@Param	body	body	schema.CreateTransactionRequest	true	"Операция"
//	@Success	201	{object}	schema.TransactionResponse
//	@Header	201	{string}	Idempotent-Replayed	"true: такой запрос уже был, вернулась прежняя запись"
//	@Failure	400	{object}	httpx.ErrorResponse	"invalid_request, invalid_amount, idempotency_key_required, idempotency_key_invalid"
//	@Failure	404	{object}	httpx.ErrorResponse	"account_not_found, category_not_found"
//	@Failure	409	{object}	httpx.ErrorResponse	"idempotency_key_reused"
//	@Security	Bearer
//	@Router	/transactions [post]
func (h *TransactionHandler) Create(c *gin.Context) {
	var req schema.CreateTransactionRequest
	if !httpx.BindJSON(c, &req) {
		return
	}

	in := model.Transaction{
		AccountID:   req.AccountID,
		CategoryID:  req.CategoryID,
		Amount:      req.Amount,
		Description: req.Description,
	}
	if req.OccurredAt != nil {
		in.OccurredAt = *req.OccurredAt
	}

	t, replayed, err := h.svc.Create(c.Request.Context(), httpx.UserID(c), c.GetHeader("Idempotency-Key"), in)
	respondCreated(c, t, replayed, err)
}

// CreateTransfer создаёт перевод.
//
//	@Summary	Перевод между своими счетами
//	@Description	В отчёты о доходах и расходах не входит.
//	@ID	createTransfer
//	@Tags	transactions
//	@Accept	json
//	@Produce	json
//	@Param	Idempotency-Key	header	string	true	"Любая уникальная строка. Повтор с тем же ключом не создаст вторую запись"	maxlength(255)
//	@Param	body	body	schema.CreateTransferRequest	true	"Перевод"
//	@Success	201	{object}	schema.TransactionResponse
//	@Header	201	{string}	Idempotent-Replayed	"true: такой запрос уже был, вернулась прежняя запись"
//	@Failure	400	{object}	httpx.ErrorResponse	"invalid_request, invalid_amount, transfer_same_account, transfer_currency_mismatch, idempotency_key_required, idempotency_key_invalid"
//	@Failure	404	{object}	httpx.ErrorResponse	"account_not_found"
//	@Failure	409	{object}	httpx.ErrorResponse	"idempotency_key_reused, default_category_kind"
//	@Security	Bearer
//	@Router	/transfers [post]
func (h *TransactionHandler) CreateTransfer(c *gin.Context) {
	var req schema.CreateTransferRequest
	if !httpx.BindJSON(c, &req) {
		return
	}

	in := model.Transaction{
		AccountID:         req.FromAccountID,
		TransferAccountID: &req.ToAccountID,
		Amount:            req.Amount,
		Description:       req.Description,
	}
	if req.OccurredAt != nil {
		in.OccurredAt = *req.OccurredAt
	}

	t, replayed, err := h.svc.CreateTransfer(c.Request.Context(), httpx.UserID(c), c.GetHeader("Idempotency-Key"), in)
	respondCreated(c, t, replayed, err)
}

func respondCreated(c *gin.Context, t model.Transaction, replayed bool, err error) {
	if err != nil {
		_ = c.Error(err)
		return
	}

	if replayed {
		c.Header("Idempotent-Replayed", "true")
	}

	c.JSON(http.StatusCreated, toTransactionResponse(t))
}

// Get возвращает операцию.
//
//	@Summary	Одна операция
//	@ID	getTransaction
//	@Tags	transactions
//	@Produce	json
//	@Param	id	path	int	true	"Номер операции"	minimum(1)
//	@Success	200	{object}	schema.TransactionResponse
//	@Failure	400	{object}	httpx.ErrorResponse	"invalid_request"
//	@Failure	404	{object}	httpx.ErrorResponse	"not_found"
//	@Security	Bearer
//	@Router	/transactions/{id} [get]
func (h *TransactionHandler) Get(c *gin.Context) {
	id, ok := httpx.ParamID(c, "id")
	if !ok {
		return
	}

	t, err := h.svc.Get(c.Request.Context(), httpx.UserID(c), id)
	if err != nil {
		_ = c.Error(err)
		return
	}

	c.JSON(http.StatusOK, toTransactionResponse(t))
}

// Update меняет операцию.
//
//	@Summary	Изменить операцию
//	@ID	updateTransaction
//	@Tags	transactions
//	@Accept	json
//	@Produce	json
//	@Param	id	path	int	true	"Номер операции"	minimum(1)
//	@Param	body	body	schema.UpdateTransactionRequest	true	"Только то, что меняется"
//	@Success	200	{object}	schema.TransactionResponse
//	@Failure	400	{object}	httpx.ErrorResponse	"invalid_request, nothing_to_update, invalid_amount, category_kind_mismatch, remember_without_category, nothing_to_remember, transfer_same_account, transfer_currency_mismatch"
//	@Failure	404	{object}	httpx.ErrorResponse	"not_found, category_not_found, account_not_found"
//	@Security	Bearer
//	@Router	/transactions/{id} [patch]
func (h *TransactionHandler) Update(c *gin.Context) {
	id, ok := httpx.ParamID(c, "id")
	if !ok {
		return
	}

	var req schema.UpdateTransactionRequest
	if !httpx.BindJSON(c, &req) {
		return
	}

	t, err := h.svc.Update(c.Request.Context(), httpx.UserID(c), id, model.TransactionPatch{
		CategoryID:  req.CategoryID,
		Amount:      req.Amount,
		OccurredAt:  req.OccurredAt,
		Description: req.Description,

		TransferAccountID: req.TransferAccountID,
	}, req.Remember)
	if err != nil {
		_ = c.Error(err)
		return
	}

	c.JSON(http.StatusOK, toTransactionResponse(t))
}

// Delete удаляет операцию.
//
//	@Summary	Удалить операцию
//	@ID	removeTransaction
//	@Tags	transactions
//	@Produce	json
//	@Param	id	path	int	true	"Номер операции"	minimum(1)
//	@Success	204
//	@Failure	400	{object}	httpx.ErrorResponse	"invalid_request"
//	@Failure	404	{object}	httpx.ErrorResponse	"not_found"
//	@Security	Bearer
//	@Router	/transactions/{id} [delete]
func (h *TransactionHandler) Delete(c *gin.Context) {
	id, ok := httpx.ParamID(c, "id")
	if !ok {
		return
	}

	if err := h.svc.Delete(c.Request.Context(), httpx.UserID(c), id); err != nil {
		_ = c.Error(err)
		return
	}

	c.Status(http.StatusNoContent)
}

// List возвращает историю.
//
//	@Summary	История операций
//	@Description	Новые первыми.
//	@ID	listTransactions
//	@Tags	transactions
//	@Produce	json
//	@Param	account_id	query	int	false	"Только этот счёт, вместе с переводами на него"	minimum(1)
//	@Param	category_id	query	int	false	"Только эта категория"	minimum(1)
//	@Param	from	query	string	false	"С этого дня (2026-12-01) или точного времени (RFC3339)"
//	@Param	to	query	string	false	"По этот день или точное время включительно. Дни по UTC"
//	@Param	limit	query	int	false	"Сколько вернуть"	minimum(1)	maximum(200)	default(50)
//	@Param	offset	query	int	false	"Сколько пропустить. Для длинной истории лучше cursor"	minimum(0)
//	@Param	cursor	query	string	false	"Значение X-Next-Cursor из прошлого ответа"
//	@Success	200	{array}	schema.TransactionResponse
//	@Header	200	{string}	X-Next-Cursor	"передать в cursor, чтобы получить следующую страницу. Нет заголовка: это последняя"
//	@Failure	400	{object}	httpx.ErrorResponse	"invalid_request, invalid_period, invalid_cursor, cursor_with_offset"
//	@Security	Bearer
//	@Router	/transactions [get]
func (h *TransactionHandler) List(c *gin.Context) {
	var q schema.ListTransactionsQuery
	if !httpx.BindQuery(c, &q) {
		return
	}

	limit := q.Limit
	if limit == 0 {
		limit = model.DefaultPageLimit
	}

	list, err := h.svc.List(c.Request.Context(), httpx.UserID(c), model.TransactionFilter{
		AccountID:  q.AccountID,
		CategoryID: q.CategoryID,
		From:       q.Start,
		To:         q.End,
		Limit:      limit,
		Offset:     q.Offset,
		After:      q.After,
	})

	if err != nil {
		_ = c.Error(err)
		return
	}

	out := make([]schema.TransactionResponse, 0, len(list))
	for _, t := range list {
		out = append(out, toTransactionResponse(t))
	}

	if len(list) == limit {
		last := list[len(list)-1]
		c.Header("X-Next-Cursor", schema.EncodeCursor(model.Cursor{
			OccurredAt: last.OccurredAt,
			ID:         last.ID,
		}))
	}

	c.JSON(http.StatusOK, out)
}

func Register(r gin.IRoutes, svc TransactionService, files FileStore) {
	h := &TransactionHandler{svc: svc, files: files}
	r.POST("/transactions", h.Create)
	r.POST("/transfers", h.CreateTransfer)
	r.GET("/transactions", h.List)
	r.GET("/transactions/export", h.Export)
	r.GET("/transactions/duplicates", h.Duplicates)
	r.POST("/transactions/duplicates/ignore", h.IgnoreDuplicate)
	r.GET("/transactions/:id", h.Get)
	r.PATCH("/transactions/:id", h.Update)
	r.DELETE("/transactions/:id", h.Delete)
}
