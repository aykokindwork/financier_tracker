package model

import "time"

const (
	CategoryKindIncome  = "income"
	CategoryKindExpense = "expense"
)

// RuleKey это название операции и направление денег.
type RuleKey struct {
	MerchantKey string
	Kind        string
}

type Category struct {
	ID        int64 `gorm:"primaryKey"`
	UserID    int64
	Name      string
	Kind      string
	CreatedAt time.Time
}
