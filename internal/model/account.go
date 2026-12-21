package model

import "time"

type Account struct {
	ID        int64 `gorm:"primaryKey"`
	UserID    int64
	Name      string
	Currency  string
	CreatedAt time.Time
}
