package audit

import (
	"time"
)

type Record struct {
	RequestID  string            `json:"request_id"`
	CreatedAt  time.Time         `json:"created_at"`
	UserID     int64             `json:"user_id"`
	Method     string            `json:"method"`
	Path       string            `json:"path"`
	Query      string            `json:"query"`
	Status     int               `json:"status"`
	DurationMS int64             `json:"duration_ms"`
	Headers    map[string]string `json:"headers"`
	Body       string            `json:"body"`
}

type Sink interface {
	Save(Record)
}
