package model

import "time"

type Account struct {
	ID        int64 `gorm:"primaryKey"`
	UserID    int64
	Name      string
	Currency  string
	CreatedAt time.Time

	// Точка отсчёта баланса: сколько было в конце дня OpeningDate. Либо заданы оба поля, либо ни одного.
	OpeningAmount *int64
	OpeningDate   *time.Time
}

// AccountBalance это счёт и сколько на нём сейчас. Баланс нигде не хранится, его считает запрос.
type AccountBalance struct {
	Account
	Balance int64
}
