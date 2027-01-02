package model

import (
	"time"

	"gorm.io/gorm"
)

type Account struct {
	ID        int64 `gorm:"primaryKey"`
	UserID    int64
	Name      string
	Currency  string
	CreatedAt time.Time

	// Точка отсчёта баланса: сколько было в конце дня OpeningDate. Заданы либо все поля, либо ни одного.
	OpeningAmount *int64
	OpeningDate   *time.Time
	OpeningSource *string

	DeletedAt gorm.DeletedAt // с этим типом GORM сам прячет удалённые счета
}

const (
	OpeningManual    = "manual"
	OpeningStatement = "statement"
)

// TakesStatement: можно ли поставить точку отсчёта из выписки. Введённую человеком не меняем никогда,
// взятую из другой выписки только на более позднюю.
func (a Account) TakesStatement(date time.Time) bool {
	if a.OpeningDate == nil {
		return true
	}

	return *a.OpeningSource == OpeningStatement && a.OpeningDate.Before(date)
}

// WithStatement возвращает счёт с точкой отсчёта из выписки. В базу не пишет.
func (a Account) WithStatement(amount int64, date time.Time) Account {
	source := OpeningStatement
	a.OpeningAmount, a.OpeningDate, a.OpeningSource = &amount, &date, &source
	return a
}

// AccountBalance это счёт и сколько на нём сейчас. Баланс нигде не хранится, его считает запрос.
type AccountBalance struct {
	Account
	Balance int64
}
