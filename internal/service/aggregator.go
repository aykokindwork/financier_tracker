package service

import (
	"context"
	"encoding/json"
	"log/slog"
	"strconv"

	"github.com/aykokindwork/financier_tracker/internal/model"
	"github.com/aykokindwork/financier_tracker/internal/platform/brokers/kafkax"
)

type AggregateRepo interface {
	Apply(ctx context.Context, eventID int64, deltas []model.TotalDelta) error
}

type Aggregator struct{ repo AggregateRepo }

func NewAggregator(repo AggregateRepo) *Aggregator {
	return &Aggregator{repo: repo}
}

func (a *Aggregator) Handle(ctx context.Context, m kafkax.Message) error {
	id, err := strconv.ParseInt(m.Headers["event_id"], 10, 64)
	var deltas []model.TotalDelta
	if err == nil {
		deltas, err = totalDeltas(m.Headers["event_type"], m.Value)
	}

	if err != nil {
		slog.Warn("skip bad message", "err", err)
		return nil
	}

	if deltas == nil {
		slog.Warn("skip unknown event", "event_type", m.Headers["event_type"], "event_id", id)
		return nil
	}

	return a.repo.Apply(ctx, id, deltas)
}

// totalDeltas переводит событие в поправки к месячным суммам. Для незнакомого типа возвращает nil.
func totalDeltas(eventType string, payload []byte) ([]model.TotalDelta, error) {
	switch eventType {
	case model.EventTransactionCreated:
		var ev model.TransactionCreated
		if err := json.Unmarshal(payload, &ev); err != nil {
			return nil, err
		}

		return []model.TotalDelta{newDelta(ev, ev.CategoryID, 1)}, nil
	case model.EventTransactionCategory:
		var ev model.TransactionCategoryChanged
		if err := json.Unmarshal(payload, &ev); err != nil {
			return nil, err
		}

		// Из старой категории вычитаем, к новой прибавляем.
		return []model.TotalDelta{
			newDelta(ev.TransactionCreated, ev.OldCategoryID, -1),
			newDelta(ev.TransactionCreated, ev.CategoryID, 1),
		}, nil
	default:
		return nil, nil
	}
}

// newDelta: sign 1 добавляет операцию в категорию, -1 убирает.
func newDelta(ev model.TransactionCreated, categoryID, sign int64) model.TotalDelta {
	return model.TotalDelta{
		UserID:     ev.UserID,
		AccountID:  ev.AccountID,
		CategoryID: categoryID,
		OccurredAt: ev.OccurredAt,
		Amount:     sign * ev.Amount,
		Count:      sign,
	}
}
