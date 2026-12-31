package model

import "time"

const (
	EventTransactionCreated  = "transaction.created"
	EventTransactionCategory = "transaction.category_changed"
)

type TransactionCreated struct {
	UserID     int64     `json:"user_id"`
	AccountID  int64     `json:"account_id"`
	CategoryID int64     `json:"category_id"`
	Amount     int64     `json:"amount"`
	OccurredAt time.Time `json:"occurred_at"`
}

// TransactionCategoryChanged: CategoryID это новая категория, остальные поля операции не менялись.
type TransactionCategoryChanged struct {
	TransactionCreated
	OldCategoryID int64 `json:"old_category_id"`
}
