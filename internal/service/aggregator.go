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
	Apply(ctx context.Context, eventID int64, ev model.TransactionCreated) error
}

type Aggregator struct{ repo AggregateRepo }

func NewAggregator(repo AggregateRepo) *Aggregator {
	return &Aggregator{repo: repo}
}

func (a *Aggregator) Handle(ctx context.Context, m kafkax.Message) error {
	id, err := strconv.ParseInt(m.Headers["event_id"], 10, 64)
	var ev model.TransactionCreated
	if err == nil {
		err = json.Unmarshal(m.Value, &ev)
	}

	if err != nil {
		slog.Warn("skip bad message", "err", err)
		return nil
	}

	return a.repo.Apply(ctx, id, ev)
}
