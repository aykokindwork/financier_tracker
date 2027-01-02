package schema

import (
	"encoding/base64"
	"strconv"
	"strings"
	"time"

	"github.com/aykokindwork/financier_tracker/internal/features/transaction/model"
	"github.com/aykokindwork/financier_tracker/internal/platform/app/apperr"
	"github.com/aykokindwork/financier_tracker/internal/platform/web/httpx"
)

// CreateTransactionRequest: тег validate читает только описание API. Сумму проверяет сервис, у него своя ошибка invalid_amount.
type CreateTransactionRequest struct {
	AccountID   int64      `json:"account_id"  binding:"required,gt=0"`
	CategoryID  int64      `json:"category_id" binding:"required,gt=0"`
	Amount      int64      `json:"amount" validate:"required" minimum:"1"`
	OccurredAt  *time.Time `json:"occurred_at"`
	Description string     `json:"description" binding:"max=500"`
}

type CreateTransferRequest struct {
	FromAccountID int64      `json:"from_account_id" binding:"required,gt=0"`
	ToAccountID   int64      `json:"to_account_id"   binding:"required,gt=0"`
	Amount        int64      `json:"amount" validate:"required" minimum:"1"`
	OccurredAt    *time.Time `json:"occurred_at"`
	Description   string     `json:"description" binding:"max=500"`
}

// UpdateTransactionRequest: указатели отличают «поле не прислали» от «прислали пустое».
type UpdateTransactionRequest struct {
	CategoryID  *int64     `json:"category_id" binding:"omitempty,gt=0"`
	Amount      *int64     `json:"amount" minimum:"1"`
	OccurredAt  *time.Time `json:"occurred_at"`
	Description *string    `json:"description" binding:"omitempty,max=500"`
	Remember    bool       `json:"remember"`

	// Второй счёт: операция становится переводом. 0: снова обычная операция.
	TransferAccountID *int64 `json:"transfer_account_id" binding:"omitempty,gte=0"`
}

func (r *UpdateTransactionRequest) Validate() error {
	if r.Remember && r.CategoryID == nil {
		return apperr.ErrRememberCategory
	}

	if r.CategoryID == nil && r.Amount == nil && r.OccurredAt == nil && r.Description == nil &&
		r.TransferAccountID == nil {
		return apperr.ErrNothingToUpdate
	}

	return nil
}

type ListTransactionsQuery struct {
	AccountID  *int64        `form:"account_id"  binding:"omitempty,gt=0"`
	CategoryID *int64        `form:"category_id" binding:"omitempty,gt=0"`
	From       string        `form:"from"` // день или RFC3339
	To         string        `form:"to"`   // день или RFC3339, включительно
	Limit      int           `form:"limit"  binding:"omitempty,gte=1,lte=200"`
	Offset     int           `form:"offset" binding:"omitempty,gte=0"`
	Cursor     string        `form:"cursor"`
	After      *model.Cursor `form:"-"`
	Start      *time.Time    `form:"-"`
	End        *time.Time    `form:"-"`
}

func (q *ListTransactionsQuery) Validate() (err error) {
	if q.Start, q.End, err = httpx.ParseMoments(q.From, q.To); err != nil {
		return err
	}

	if q.Cursor != "" {
		if q.Offset > 0 {
			return apperr.ErrCursorWithOffset
		}

		after, err := decodeCursor(q.Cursor)
		if err != nil {
			return err
		}

		q.After = after
	}

	return nil

}

func EncodeCursor(c model.Cursor) string {
	raw := c.OccurredAt.UTC().Format(time.RFC3339Nano) + "|" + strconv.FormatInt(c.ID, 10)
	return base64.RawURLEncoding.EncodeToString([]byte(raw))
}

func decodeCursor(s string) (*model.Cursor, error) {
	raw, err := base64.RawURLEncoding.DecodeString(s)
	if err != nil {
		return nil, apperr.ErrInvalidCursor
	}

	ts, idStr, ok := strings.Cut(string(raw), "|")
	if !ok {
		return nil, apperr.ErrInvalidCursor
	}

	at, err := time.Parse(time.RFC3339Nano, ts)
	if err != nil {
		return nil, apperr.ErrInvalidCursor
	}

	id, err := strconv.ParseInt(idStr, 10, 64)
	if err != nil || id <= 0 {
		return nil, apperr.ErrInvalidCursor
	}

	return &model.Cursor{
		OccurredAt: at,
		ID:         id,
	}, nil
}

type TransactionResponse struct {
	ID          int64     `json:"id"`
	AccountID   int64     `json:"account_id"`
	CategoryID  int64     `json:"category_id"`
	Kind        string    `json:"kind" enums:"income,expense"`
	Amount      int64     `json:"amount"`
	OccurredAt  time.Time `json:"occurred_at"`
	Description string    `json:"description"`
	CreatedAt   time.Time `json:"created_at"`

	TransferAccountID *int64 `json:"transfer_account_id"` // null у обычной операции
}
