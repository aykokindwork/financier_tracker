package model

type OutboxEvent struct {
	ID          int64
	EventType   string
	UserID      int64
	Payload     []byte
	TraceParent string
}

// OutboxBacklog это очередь событий, ещё не отправленных в Kafka.
type OutboxBacklog struct {
	Count         int64
	OldestSeconds float64
}
