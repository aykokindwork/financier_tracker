package service

import (
	"context"
	"log/slog"
	"math"

	"github.com/aykokindwork/financier_tracker/internal/features/outbox/model"
	"github.com/aykokindwork/financier_tracker/internal/platform/observability/metrics"
)

type OutboxBacklogRepo interface {
	Backlog(ctx context.Context) (model.OutboxBacklog, error)
}

// WatchOutbox обновляет метрики очереди outbox, пока не отменят ctx.
func WatchOutbox(ctx context.Context, repo OutboxBacklogRepo) {
	metrics.Poll(ctx, func(pctx context.Context) {
		b, err := repo.Backlog(pctx)
		if err != nil {
			if ctx.Err() == nil {
				slog.Warn("outbox backlog", "err", err)
			}

			// NaN значит «неизвестно». Старое число выглядело бы как «всё хорошо».
			metrics.OutboxUnpublished.Set(math.NaN())
			metrics.OutboxOldest.Set(math.NaN())
			return
		}

		metrics.OutboxUnpublished.Set(float64(b.Count))
		metrics.OutboxOldest.Set(b.OldestSeconds)
	})
}
