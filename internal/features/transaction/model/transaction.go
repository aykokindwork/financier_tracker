package model

import (
	"time"

	"gorm.io/gorm"
)

type Transaction struct {
	ID             int64 `gorm:"primaryKey"`
	UserID         int64
	AccountID      int64
	CategoryID     int64
	Kind           string
	Amount         int64
	OccurredAt     time.Time
	Description    string
	CreatedAt      time.Time
	IdempotencyKey *string
	RequestHash    *string
	DeletedAt      gorm.DeletedAt // с этим типом GORM сам прячет удалённые операции
}

// TransactionPatch: nil значит «поле не меняем».
type TransactionPatch struct {
	CategoryID  *int64
	Amount      *int64
	OccurredAt  *time.Time
	Description *string
}

type TransactionFilter struct {
	AccountID  *int64
	CategoryID *int64
	From       *time.Time
	To         *time.Time
	Limit      int
	Offset     int
	After      *Cursor
}

const DefaultPageLimit = 50

type Cursor struct {
	OccurredAt time.Time
	ID         int64
}
