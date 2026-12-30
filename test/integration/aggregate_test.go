//go:build integration

package integration_test

import (
	"context"
	"fmt"
	"net/http"
	"strconv"
	"testing"

	"github.com/aykokindwork/financier_tracker/internal/model"
	"github.com/aykokindwork/financier_tracker/internal/platform/brokers/kafkax"
	"github.com/aykokindwork/financier_tracker/internal/repository"
	"github.com/aykokindwork/financier_tracker/internal/service"
	"github.com/stretchr/testify/require"
)

func TestAggregatorDB_Idempotent(t *testing.T) {
	e := newEnv(t)
	u := e.newUser(t, "a@b.com")
	for i, amount := range []int64{100, 250} {
		r := e.call(t, "POST", "/transactions", u.token, idem(fmt.Sprint(i)), txBody(u, amount))
		require.Equal(t, http.StatusCreated, r.status, string(r.body))
	}

	var events []model.OutboxEvent
	require.NoError(t, e.db.Raw("SELECT id, event_type, payload FROM outbox_events ORDER BY id").Scan(&events).Error)

	agg := service.NewAggregator(repository.NewAggregateRepository(e.db))
	for range 2 { // каждое событие приходит дважды
		for _, ev := range events {
			require.NoError(t, agg.Handle(context.Background(), kafkax.Message{
				Value:   ev.Payload,
				Headers: map[string]string{"event_id": strconv.FormatInt(ev.ID, 10), "event_type": ev.EventType},
			}))
		}
	}

	var got struct{ Total, Count int64 }
	require.NoError(t, e.db.Raw("SELECT SUM(total)::bigint AS total, SUM(count)::bigint AS count FROM monthly_totals").Scan(&got).Error)
	require.EqualValues(t, 350, got.Total)
	require.EqualValues(t, 2, got.Count)
}
