package audit

import (
	"time"
)

type Record struct {
	RequestID  string            `json:"request_id" bson:"_id"`
	CreatedAt  time.Time         `json:"created_at" bson:"created_at"`
	UserID     int64             `json:"user_id" bson:"user_id"`
	Method     string            `json:"method" bson:"method"`
	Path       string            `json:"path" bson:"path"`
	Query      string            `json:"query" bson:"query"`
	Status     int               `json:"status" bson:"status"`
	DurationMS int64             `json:"duration_ms" bson:"duration_ms"`
	Headers    map[string]string `json:"headers" bson:"headers"`
	Body       string            `json:"body" bson:"body"`
}

type Sink interface {
	Save(Record)
}
