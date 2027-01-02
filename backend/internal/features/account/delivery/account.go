package delivery

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/aykokindwork/financier_tracker/internal/features/account/model"
	"github.com/aykokindwork/financier_tracker/internal/features/account/schema"
	"github.com/aykokindwork/financier_tracker/internal/platform/web/httpx"
	"github.com/gin-gonic/gin"
)

type AccountService interface {
	Create(ctx context.Context, userID int64, name, currency string) (model.Account, error)
	List(ctx context.Context, userID int64) ([]model.AccountBalance, error)
	Rename(ctx context.Context, userID, id int64, name string) (model.AccountBalance, error)
	Delete(ctx context.Context, userID, id int64) error
	Get(ctx context.Context, userID, id int64) (model.AccountBalance, error)
	SetOpening(ctx context.Context, userID, id, amount int64, date time.Time) (model.AccountBalance, error)
}

type AccountHandler struct{ svc AccountService }

func toAccountResponse(a model.AccountBalance) schema.AccountResponse {
	return schema.AccountResponse{
		ID:        a.ID,
		Name:      a.Name,
		Currency:  a.Currency,
		CreatedAt: a.CreatedAt,
		Balance:   a.Balance,
		Opening:   schema.NewOpening(a.Account),
	}
}

// Create создаёт счёт.
//
//	@Summary	Создать счёт
//	@ID	createAccount
//	@Tags	accounts
//	@Accept	json
//	@Produce	json
//	@Param	body	body	schema.CreateAccountRequest	true	"Название и валюта"
//	@Success	201	{object}	schema.AccountResponse
//	@Failure	400	{object}	httpx.ErrorResponse	"invalid_request, invalid_name"
//	@Failure	409	{object}	httpx.ErrorResponse	"already_exists"
//	@Security	Bearer
//	@Router	/accounts [post]
func (h *AccountHandler) Create(c *gin.Context) {
	var req schema.CreateAccountRequest
	if !httpx.BindJSON(c, &req) {
		return
	}

	a, err := h.svc.Create(c.Request.Context(), httpx.UserID(c), req.Name, req.Currency)
	if err != nil {
		_ = c.Error(err)
		return
	}

	c.JSON(http.StatusCreated, toAccountResponse(model.AccountBalance{Account: a})) // новый счёт пустой
}

// List возвращает счета.
//
//	@Summary	Счета с балансами
//	@ID	listAccounts
//	@Tags	accounts
//	@Produce	json
//	@Success	200	{array}	schema.AccountResponse
//	@Security	Bearer
//	@Router	/accounts [get]
func (h *AccountHandler) List(c *gin.Context) {
	list, err := h.svc.List(c.Request.Context(), httpx.UserID(c))
	if err != nil {
		_ = c.Error(err)
		return
	}

	out := make([]schema.AccountResponse, 0, len(list)) // не nil, чтобы вернулся [], а не null
	for _, a := range list {
		out = append(out, toAccountResponse(a))
	}

	c.JSON(http.StatusOK, out)
}

// Get возвращает один счёт.
//
//	@Summary	Один счёт
//	@ID	getAccount
//	@Tags	accounts
//	@Produce	json
//	@Param	id	path	int	true	"Номер счёта"	minimum(1)
//	@Success	200	{object}	schema.AccountResponse
//	@Failure	400	{object}	httpx.ErrorResponse	"invalid_request"
//	@Failure	404	{object}	httpx.ErrorResponse	"not_found"
//	@Security	Bearer
//	@Router	/accounts/{id} [get]
func (h *AccountHandler) Get(c *gin.Context) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		httpx.Invalid(c, errors.New("invalid id"))
		return
	}

	a, err := h.svc.Get(c.Request.Context(), httpx.UserID(c), id)
	if err != nil {
		_ = c.Error(err)
		return
	}

	c.JSON(http.StatusOK, toAccountResponse(a))
}

// SetOpening задаёт точку отсчёта.
//
//	@Summary	Задать остаток на конец дня
//	@Description	Баланс считается от этого остатка: операции до конца этого дня на него не влияют.
//	@ID	setAccountOpening
//	@Tags	accounts
//	@Accept	json
//	@Produce	json
//	@Param	id	path	int	true	"Номер счёта"	minimum(1)
//	@Param	body	body	schema.SetOpeningRequest	true	"Остаток и день"
//	@Success	200	{object}	schema.AccountResponse
//	@Failure	400	{object}	httpx.ErrorResponse	"invalid_request, invalid_opening_date"
//	@Failure	404	{object}	httpx.ErrorResponse	"not_found"
//	@Security	Bearer
//	@Router	/accounts/{id}/opening [put]
func (h *AccountHandler) SetOpening(c *gin.Context) {
	id, ok := httpx.ParamID(c, "id")
	if !ok {
		return
	}

	var req schema.SetOpeningRequest
	if !httpx.BindJSON(c, &req) {
		return
	}

	a, err := h.svc.SetOpening(c.Request.Context(), httpx.UserID(c), id, *req.Amount, req.Day)
	if err != nil {
		_ = c.Error(err)
		return
	}

	c.JSON(http.StatusOK, toAccountResponse(a))
}

// Rename меняет название.
//
//	@Summary	Переименовать счёт
//	@ID	renameAccount
//	@Tags	accounts
//	@Accept	json
//	@Produce	json
//	@Param	id	path	int	true	"Номер счёта"	minimum(1)
//	@Param	body	body	schema.RenameAccountRequest	true	"Новое название"
//	@Success	200	{object}	schema.AccountResponse
//	@Failure	400	{object}	httpx.ErrorResponse	"invalid_request, invalid_name"
//	@Failure	404	{object}	httpx.ErrorResponse	"not_found"
//	@Failure	409	{object}	httpx.ErrorResponse	"already_exists"
//	@Security	Bearer
//	@Router	/accounts/{id} [patch]
func (h *AccountHandler) Rename(c *gin.Context) {
	id, ok := httpx.ParamID(c, "id")
	if !ok {
		return
	}

	var req schema.RenameAccountRequest
	if !httpx.BindJSON(c, &req) {
		return
	}

	out, err := h.svc.Rename(c.Request.Context(), httpx.UserID(c), id, req.Name)
	if err != nil {
		_ = c.Error(err)
		return
	}

	c.JSON(http.StatusOK, toAccountResponse(out))
}

// Delete удаляет счёт.
//
//	@Summary	Удалить пустой счёт
//	@ID	removeAccount
//	@Tags	accounts
//	@Produce	json
//	@Param	id	path	int	true	"Номер счёта"	minimum(1)
//	@Success	204
//	@Failure	400	{object}	httpx.ErrorResponse	"invalid_request"
//	@Failure	404	{object}	httpx.ErrorResponse	"not_found"
//	@Failure	409	{object}	httpx.ErrorResponse	"account_in_use"
//	@Security	Bearer
//	@Router	/accounts/{id} [delete]
func (h *AccountHandler) Delete(c *gin.Context) {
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

func Register(r gin.IRoutes, svc AccountService) {
	h := &AccountHandler{svc: svc}
	r.POST("/accounts", h.Create)
	r.GET("/accounts", h.List)
	r.GET("/accounts/:id", h.Get)
	r.PUT("/accounts/:id/opening", h.SetOpening)
	r.PATCH("/accounts/:id", h.Rename)
	r.DELETE("/accounts/:id", h.Delete)
}
