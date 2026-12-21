package model

import "time"

const (
	CategoryKindIncome  = "income"
	CategoryKindExpense = "expense"
)

type Category struct {
	ID        int64 `gorm:"primaryKey"`
	UserID    int64
	Name      string
	Kind      string
	CreatedAt time.Time
}
