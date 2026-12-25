package model

type OutboxEvent struct {
	ID        int64
	EventType string
	UserID    int64
	Payload   []byte
}
