package service

import (
	"context"
	"log/slog"
	"strconv"
	"time"

	"github.com/aykokindwork/financier_tracker/internal/features/outbox/model"
	"github.com/aykokindwork/financier_tracker/internal/platform/brokers/kafkax"
	"github.com/aykokindwork/financier_tracker/internal/platform/observability/tracing"
)

const relayBatch = 100

type OutboxRepo interface {
	ProcessBatch(ctx context.Context, limit int, publish func([]model.OutboxEvent) error) (int, error)
}

type Publisher interface {
	Publish(ctx context.Context, msgs []kafkax.Message) error
}

type Relay struct {
	repo OutboxRepo
	pub  Publisher
}

func NewRelay(repo OutboxRepo, pub Publisher) *Relay {
	return &Relay{
		repo: repo,
		pub:  pub,
	}
}

func (r *Relay) Run(ctx context.Context) {
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for {
		n, err := r.repo.ProcessBatch(ctx, relayBatch, func(events []model.OutboxEvent) error {
			return r.publish(ctx, events)
		})
		if err != nil && ctx.Err() == nil {
			slog.Error("outbox relay", "err", err)
		}

		if n == relayBatch {
			continue // есть ещё, не ждём
		}

		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func (r *Relay) publish(ctx context.Context, events []model.OutboxEvent) error {
	msgs := make([]kafkax.Message, len(events))
	for i, e := range events {
		spanCtx, end := tracing.Continue(ctx, e.TraceParent, "outbox.relay")
		traceParent := tracing.Inject(spanCtx)
		end(nil)

		msgs[i] = kafkax.Message{
			Key:   []byte(strconv.FormatInt(e.UserID, 10)),
			Value: e.Payload,
			Headers: map[string]string{
				"event_id":    strconv.FormatInt(e.ID, 10),
				"event_type":  e.EventType,
				"traceparent": traceParent,
			},
		}
	}

	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	return r.pub.Publish(ctx, msgs)
}
