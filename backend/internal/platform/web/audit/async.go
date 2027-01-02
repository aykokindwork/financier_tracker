package audit

import (
	"context"
	"encoding/json"
	"log/slog"
	"sync/atomic"
	"time"

	"github.com/aykokindwork/financier_tracker/internal/platform/brokers/kafkax"
)

type Publisher interface {
	Publish(ctx context.Context, msgs []kafkax.Message) error
}

type AsyncSink struct {
	queue   chan Record
	pub     Publisher
	dropped atomic.Int64
}

func NewAsyncSink(pub Publisher, size int) *AsyncSink {
	return &AsyncSink{
		queue: make(chan Record, size),
		pub:   pub,
	}
}

// Save никогда не ждёт: нет места, значит запись теряем.
func (s *AsyncSink) Save(r Record) {
	select {
	case s.queue <- r:
	default:
		slog.Warn("audit queue full", "dropped", s.dropped.Add(1))
	}
}

func (s *AsyncSink) Run(ctx context.Context) {
	for {
		select {
		case r := <-s.queue:
			_ = s.send(r)
		case <-ctx.Done():
			for len(s.queue) > 0 {
				if s.send(<-s.queue) != nil {
					return // Kafka недоступна, выключение не держим
				}
			}

			return
		}
	}
}

// send отправляет first и всё, что уже накопилось, пачкой до 100.
func (s *AsyncSink) send(first Record) error {
	batch := []Record{first}
	for len(batch) < 100 && len(s.queue) > 0 {
		batch = append(batch, <-s.queue)
	}

	msgs := make([]kafkax.Message, 0, len(batch))
	for _, r := range batch {
		value, err := json.Marshal(r)
		if err != nil {
			return err
		}

		msgs = append(msgs, kafkax.Message{
			Key:   []byte(r.RequestID),
			Value: value,
		})
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	err := s.pub.Publish(ctx, msgs)
	if err != nil {
		slog.Error("audit publish", "err", err, "lost", len(msgs))
	}

	return err
}
