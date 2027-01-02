package model

import "time"

// Tokens: Access отправляют с каждым запросом, он живёт минуты. Refresh нужен, только чтобы получить новую пару.
type Tokens struct {
	Access     string
	Refresh    string
	RefreshTTL time.Duration
}

// Rotation это замена refresh-токена: старый гаснет, новый начинает действовать.
type Rotation struct {
	SessionID string
	OldHash   []byte
	NewHash   []byte
	ExpiresAt time.Time     // новый срок сессии
	Grace     time.Duration // сколько ещё принимать старый токен
}
