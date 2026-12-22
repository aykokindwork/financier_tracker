package schema

import (
	"time"

	"github.com/aykokindwork/financier_tracker/internal/platform/apperr"
)

type CreateTransactionRequest struct {
	AccountID   int64      `json:"account_id"  binding:"required,gt=0"`
	CategoryID  int64      `json:"category_id" binding:"required,gt=0"`
	Amount      int64      `json:"amount"`
	OccurredAt  *time.Time `json:"occurred_at"`
	Description string     `json:"description" binding:"max=500"`
}

type ListTransactionsQuery struct {
	AccountID  *int64     `form:"account_id"  binding:"omitempty,gt=0"`
	CategoryID *int64     `form:"category_id" binding:"omitempty,gt=0"`
	From       *time.Time `form:"from"` // RFC3339
	To         *time.Time `form:"to"`   // RFC3339, включительно
	Limit      int        `form:"limit"  binding:"omitempty,gte=1,lte=200"`
	Offset     int        `form:"offset" binding:"omitempty,gte=0"`
}

func (q *ListTransactionsQuery) Validate() error {
	if q.From != nil && q.To != nil && q.From.After(*q.To) {
		return apperr.ErrInvalidPeriod
	}
	return nil
}

type TransactionResponse struct {
	ID          int64     `json:"id"`
	AccountID   int64     `json:"account_id"`
	CategoryID  int64     `json:"category_id"`
	Kind        string    `json:"kind"`
	Amount      int64     `json:"amount"`
	OccurredAt  time.Time `json:"occurred_at"`
	Description string    `json:"description"`
	CreatedAt   time.Time `json:"created_at"`
}
