package kafkax

import (
	"context"
	"log/slog"
	"time"

	"github.com/aykokindwork/financier_tracker/internal/platform/observability/tracing"
	"github.com/segmentio/kafka-go"
)

type Consumer struct{ r *kafka.Reader }

func NewConsumer(brokers []string, topic, group string) *Consumer {
	return &Consumer{r: kafka.NewReader(kafka.ReaderConfig{
		Brokers: brokers, Topic: topic, GroupID: group, StartOffset: kafka.FirstOffset,
	})}
}

func (c *Consumer) Run(ctx context.Context, handle func(context.Context, Message) error) {
	for {
		m, err := c.r.FetchMessage(ctx)
		if ctx.Err() != nil {
			return
		}

		if err != nil {
			slog.Error("kafka fetch", "err", err)
			if !sleep(ctx) {
				return
			}

			continue
		}

		msg := Message{
			Key:     m.Key,
			Value:   m.Value,
			Headers: map[string]string{},
		}
		for _, h := range m.Headers {
			msg.Headers[h.Key] = string(h.Value)
		}

		// Начало трейсинга
		hctx, end := tracing.Continue(ctx, msg.Headers["traceparent"], "kafka.consume")
		for err = handle(hctx, msg); err != nil; err = handle(hctx, msg) {
			slog.Error("kafka handle", "err", err, "offset", m.Offset)
			if !sleep(ctx) {
				end(err) // закрываем спан с ошибкой перед выходом
				return
			}
		}

		end(nil) // закрываем спан как успешный
		// Конец трейсинга

		if err := c.r.CommitMessages(ctx, m); err != nil && ctx.Err() == nil {
			slog.Error("kafka commit", "err", err)
		}
	}
}

func (c *Consumer) Close() error {
	return c.r.Close()
}

func sleep(ctx context.Context) bool {
	select {
	case <-ctx.Done():
		return false
	case <-time.After(time.Second):
		return true
	}
}
