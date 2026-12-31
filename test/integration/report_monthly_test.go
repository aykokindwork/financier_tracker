//go:build integration

package integration_test

import (
	"context"
	"net/http"
	"strconv"
	"testing"

	outboxmodel "github.com/aykokindwork/financier_tracker/internal/features/outbox/model"
	reportrepository "github.com/aykokindwork/financier_tracker/internal/features/report/repository"
	reportservice "github.com/aykokindwork/financier_tracker/internal/features/report/service"
	"github.com/aykokindwork/financier_tracker/internal/platform/brokers/kafkax"
	"github.com/stretchr/testify/require"
)

func TestReportDB_MonthlyMatchesRaw(t *testing.T) {
	e := newEnv(t)
	a := e.newUser(t, "a@b.com")
	b := e.newUser(t, "b@b.com")

	add := func(u user, key string, amount int64) {
		r := e.call(t, "POST", "/transactions", u.token, idem(key), txBody(u, amount))
		require.Equal(t, http.StatusCreated, r.status, string(r.body))
	}
	add(a, "1", 100)
	add(a, "2", 250)
	add(b, "3", 999) // чужая операция не должна попасть в отчёт

	// применяем события без Kafka
	var events []outboxmodel.OutboxEvent
	require.NoError(t, e.db.Raw("SELECT id, event_type, payload FROM outbox_events ORDER BY id").Scan(&events).Error)
	agg := reportservice.NewAggregator(reportrepository.NewAggregateRepository(e.db))
	for _, ev := range events {
		require.NoError(t, agg.Handle(context.Background(), kafkax.Message{
			Value:   ev.Payload,
			Headers: map[string]string{"event_id": strconv.FormatInt(ev.ID, 10), "event_type": ev.EventType},
		}))
	}

	raw := e.call(t, "GET", "/reports/categories?from=2026-12-01T00:00:00Z&to=2026-12-31T23:59:59Z", a.token, nil, nil)
	monthly := e.call(t, "GET", "/reports/monthly?month=2026-12", a.token, nil, nil)
	require.Equal(t, http.StatusOK, raw.status, string(raw.body))
	require.Equal(t, http.StatusOK, monthly.status, string(monthly.body))
	require.JSONEq(t, string(raw.body), string(monthly.body))
}
