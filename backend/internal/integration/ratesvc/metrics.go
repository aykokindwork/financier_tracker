package ratesvc

import (
	"context"
	"log/slog"
	"math"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"

	"github.com/aykokindwork/financier_tracker/internal/platform/observability/metrics"
)

var (
	bankRequests = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "bank_requests_total", Help: "Requests to the bank: ok, empty or error.",
	}, []string{"result"})

	latestAge = promauto.NewGauge(prometheus.GaugeOpts{
		Name: "rates_latest_age_days", Help: "Age of the newest stored rate.",
	})
)

// WatchAge обновляет возраст последнего курса, пока не отменят ctx.
func WatchAge(ctx context.Context, store *Store) {
	metrics.Poll(ctx, func(pctx context.Context) {
		day, ok, err := store.Latest(pctx)
		if err != nil || !ok {
			if err != nil && ctx.Err() == nil {
				slog.Warn("latest rate", "err", err)
			}

			latestAge.Set(math.NaN()) // неизвестно
			return
		}

		latestAge.Set(today().Sub(day).Hours() / 24)
	})
}
