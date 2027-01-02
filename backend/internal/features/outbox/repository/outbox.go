package repository

import (
	"context"

	"gorm.io/gorm"

	"github.com/aykokindwork/financier_tracker/internal/features/outbox/model"
)

type OutboxRepository struct{ db *gorm.DB }

func NewOutboxRepository(db *gorm.DB) *OutboxRepository {
	return &OutboxRepository{db: db}
}

// Backlog считает события, которые ещё не ушли в Kafka, и возраст самого старого в секундах.
func (r *OutboxRepository) Backlog(ctx context.Context) (model.OutboxBacklog, error) {
	var b model.OutboxBacklog
	err := r.db.WithContext(ctx).Raw(`SELECT COUNT(*) AS count,
		COALESCE(EXTRACT(EPOCH FROM now() - MIN(created_at)), 0)::float8 AS oldest_seconds
		FROM outbox_events WHERE published_at IS NULL`).Scan(&b).Error
	return b, err
}

func (r *OutboxRepository) ProcessBatch(
	ctx context.Context,
	limit int,
	publish func([]model.OutboxEvent) error,
) (int, error) {
	var n int
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var events []model.OutboxEvent
		err := tx.Raw(`SELECT id, event_type, user_id, payload, trace_parent FROM outbox_events
			WHERE published_at IS NULL ORDER BY id LIMIT ? FOR UPDATE SKIP LOCKED`, limit).Scan(&events).Error
		if err != nil || len(events) == 0 {
			return err
		}

		if err := publish(events); err != nil {
			return err
		}

		ids := make([]int64, len(events))
		for i, e := range events {
			ids[i] = e.ID
		}

		n = len(events)
		return tx.Exec("UPDATE outbox_events SET published_at = now() WHERE id IN ?", ids).Error
	})
	if err != nil {
		return 0, err
	}

	return n, nil
}
