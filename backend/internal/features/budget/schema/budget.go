package schema

import (
	"strings"
	"time"
)

type SetBudgetRequest struct {
	Amount   int64  `json:"amount" validate:"required" minimum:"1"` // validate только для описания API
	Currency string `json:"currency" binding:"required,len=3,alpha"`
}

func (r *SetBudgetRequest) Validate() error {
	r.Currency = strings.ToUpper(r.Currency)
	return nil
}

type ListBudgetsQuery struct {
	Month time.Time `form:"month" binding:"required" time_format:"2006-01" time_utc:"1"`
}

type BudgetResponse struct {
	CategoryID int64  `json:"category_id"`
	Category   string `json:"category"`
	Currency   string `json:"currency"`
	Limit      int64  `json:"limit"`
	Spent      int64  `json:"spent"`
	Left       int64  `json:"left"` // меньше нуля: лимит превышен
	Exceeded   bool   `json:"exceeded"`
}

// AlertResponse: limit и spent такие, какими были в момент предупреждения.
type AlertResponse struct {
	CategoryID int64     `json:"category_id"`
	Category   string    `json:"category"`
	Month      string    `json:"month"`
	Currency   string    `json:"currency"`
	Limit      int64     `json:"limit"`
	Spent      int64     `json:"spent"`
	CreatedAt  time.Time `json:"created_at"`
}
