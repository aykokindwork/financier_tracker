package delivery

import (
	"context"
	"errors"
	"net/http"
	"strconv"

	"github.com/aykokindwork/financier_tracker/internal/features/account/model"
	"github.com/aykokindwork/financier_tracker/internal/features/account/schema"
	"github.com/aykokindwork/financier_tracker/internal/platform/web/httpx"
	"github.com/gin-gonic/gin"
)

type AccountService interface {
	Create(ctx context.Context, userID int64, name, currency string) (model.Account, error)
	List(ctx context.Context, userID int64) ([]model.Account, error)
	Get(ctx context.Context, userID, id int64) (model.Account, error)
}

type AccountHandler struct{ svc AccountService }

func toAccountResponse(a model.Account) schema.AccountResponse {
	return schema.AccountResponse{
		ID:        a.ID,
		Name:      a.Name,
		Currency:  a.Currency,
		CreatedAt: a.CreatedAt,
	}
}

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

	c.JSON(http.StatusCreated, toAccountResponse(a))
}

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

func Register(r gin.IRoutes, svc AccountService) {
	h := &AccountHandler{svc: svc}
	r.POST("/accounts", h.Create)
	r.GET("/accounts", h.List)
	r.GET("/accounts/:id", h.Get)
}
