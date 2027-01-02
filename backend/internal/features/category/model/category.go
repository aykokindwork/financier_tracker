package model

import (
	"strings"
	"time"

	"gorm.io/gorm"
)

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
	DeletedAt gorm.DeletedAt // с этим типом GORM сам прячет удалённые категории
}

// MerchantKey это название для правила: регистр и лишние пробелы не влияют.
func MerchantKey(description string) string {
	return strings.Join(strings.Fields(strings.ToLower(description)), " ")
}
