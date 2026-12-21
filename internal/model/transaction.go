package model

import "time"

type Transaction struct {
	ID          int64 `gorm:"primaryKey"`
	UserID      int64
	AccountID   int64
	CategoryID  int64
	Kind        string
	Amount      int64
	OccurredAt  time.Time
	Description string
	CreatedAt   time.Time
}

type TransactionFilter struct {
	AccountID  *int64
	CategoryID *int64
	From       *time.Time
	To         *time.Time
	Limit      int
	Offset     int
}
