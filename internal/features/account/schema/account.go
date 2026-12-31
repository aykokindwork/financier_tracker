package schema

import (
	"strings"
	"time"

	"github.com/aykokindwork/financier_tracker/internal/platform/app/apperr"
)

type CreateAccountRequest struct {
	Name     string `json:"name"     binding:"required,max=100"`
	Currency string `json:"currency" binding:"required,len=3,alpha"`
}

func (r *CreateAccountRequest) Validate() error {
	r.Name = strings.TrimSpace(r.Name)
	r.Currency = strings.ToUpper(r.Currency)
	if r.Name == "" {
		return apperr.ErrInvalidName
	}

	return nil
}

type AccountResponse struct {
	ID        int64     `json:"id"`
	Name      string    `json:"name"`
	Currency  string    `json:"currency"`
	CreatedAt time.Time `json:"created_at"`
}
