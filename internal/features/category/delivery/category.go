package delivery

import (
	"context"
	"net/http"

	"github.com/aykokindwork/financier_tracker/internal/features/category/model"
	"github.com/aykokindwork/financier_tracker/internal/features/category/schema"
	"github.com/aykokindwork/financier_tracker/internal/platform/web/httpx"
	"github.com/gin-gonic/gin"
)

type CategoryService interface {
	Create(ctx context.Context, userID int64, name, kind string) (model.Category, error)
	List(ctx context.Context, userID int64) ([]model.Category, error)
	Rename(ctx context.Context, userID, id int64, name string) (model.Category, error)
	Delete(ctx context.Context, userID, id int64) error
}

type CategoryHandler struct{ svc CategoryService }

func toCategoryResponse(c model.Category) schema.CategoryResponse {
	return schema.CategoryResponse{
		ID:        c.ID,
		Name:      c.Name,
		Kind:      c.Kind,
		CreatedAt: c.CreatedAt,
	}
}

func (h *CategoryHandler) Create(c *gin.Context) {
	var req schema.CreateCategoryRequest
	if !httpx.BindJSON(c, &req) {
		return
	}

	cat, err := h.svc.Create(c.Request.Context(), httpx.UserID(c), req.Name, req.Kind)
	if err != nil {
		_ = c.Error(err)
		return
	}

	c.JSON(http.StatusCreated, toCategoryResponse(cat))
}

func (h *CategoryHandler) List(c *gin.Context) {
	list, err := h.svc.List(c.Request.Context(), httpx.UserID(c))
	if err != nil {
		_ = c.Error(err)
		return
	}

	out := make([]schema.CategoryResponse, 0, len(list))
	for _, cat := range list {
		out = append(out, toCategoryResponse(cat))
	}

	c.JSON(http.StatusOK, out)
}

func (h *CategoryHandler) Rename(c *gin.Context) {
	id, ok := httpx.ParamID(c, "id")
	if !ok {
		return
	}

	var req schema.RenameCategoryRequest
	if !httpx.BindJSON(c, &req) {
		return
	}

	out, err := h.svc.Rename(c.Request.Context(), httpx.UserID(c), id, req.Name)
	if err != nil {
		_ = c.Error(err)
		return
	}

	c.JSON(http.StatusOK, toCategoryResponse(out))
}

func (h *CategoryHandler) Delete(c *gin.Context) {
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

func Register(r gin.IRoutes, svc CategoryService) {
	h := &CategoryHandler{svc: svc}
	r.POST("/categories", h.Create)
	r.GET("/categories", h.List)
	r.PATCH("/categories/:id", h.Rename)
	r.DELETE("/categories/:id", h.Delete)
}
