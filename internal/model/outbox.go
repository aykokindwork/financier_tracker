package model

import "time"

const (
	EventTransactionCreated  = "transaction.created"
	EventTransactionCategory = "transaction.category_changed"
)

type OutboxEvent struct {
	ID          int64
	EventType   string
	UserID      int64
	Payload     []byte
	TraceParent string
}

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

// TotalDelta это поправка к одной строке monthly_totals.
type TotalDelta struct {
	UserID     int64
	AccountID  int64
	CategoryID int64
	OccurredAt time.Time
	Amount     int64
	Count      int64
}

// OutboxBacklog это очередь событий, ещё не отправленных в Kafka.
type OutboxBacklog struct {
	Count         int64
	OldestSeconds float64
}
