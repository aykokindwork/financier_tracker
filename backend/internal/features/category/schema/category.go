package schema

import (
	"strings"
	"time"

	"github.com/aykokindwork/financier_tracker/internal/platform/app/apperr"
)

// RenameCategoryRequest: вид сменить нельзя, старые расходы стали бы доходами.
type RenameCategoryRequest struct {
	Name string `json:"name" binding:"required,max=100"`
}

func (r *RenameCategoryRequest) Validate() error {
	r.Name = strings.TrimSpace(r.Name)
	if r.Name == "" {
		return apperr.ErrInvalidName
	}

	return nil
}

type CreateCategoryRequest struct {
	Name string `json:"name" binding:"required,max=100"`
	Kind string `json:"kind" binding:"required,oneof=income expense"`
}

func (r *CreateCategoryRequest) Validate() error {
	r.Name = strings.TrimSpace(r.Name)
	if r.Name == "" {
		return apperr.ErrInvalidName
	}

	return nil
}

type CategoryResponse struct {
	ID        int64     `json:"id"`
	Name      string    `json:"name"`
	Kind      string    `json:"kind" enums:"income,expense"`
	CreatedAt time.Time `json:"created_at"`
}
