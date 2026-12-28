package model

import "time"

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
