package model

import (
	"time"
)

type User struct {
	ID           int64 `gorm:"primaryKey"`
	Email        string
	PasswordHash string `json:"-"`
	CreatedAt    time.Time
}
