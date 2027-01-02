//go:build integration

package integration_test

import (
	"context"
	"fmt"
	"math"
	"net/http"
	"strconv"
	"testing"
	"time"

	outboxmodel "github.com/aykokindwork/financier_tracker/internal/features/outbox/model"
	reportrepository "github.com/aykokindwork/financier_tracker/internal/features/report/repository"
	reportservice "github.com/aykokindwork/financier_tracker/internal/features/report/service"
	transactionmodel "github.com/aykokindwork/financier_tracker/internal/features/transaction/model"
	"github.com/aykokindwork/financier_tracker/internal/platform/app/apperr"
	"github.com/aykokindwork/financier_tracker/internal/platform/brokers/kafkax"
	"github.com/stretchr/testify/require"
)

func TestAggregatorDB_Idempotent(t *testing.T) {
	e := newEnv(t)
	u := e.newUser(t, "a@b.com")
	for i, amount := range []int64{100, 250} {
		r := e.call(t, "POST", "/transactions", u.token, idem(fmt.Sprint(i)), txBody(u, amount))
		require.Equal(t, http.StatusCreated, r.status, string(r.body))
	}

	var events []outboxmodel.OutboxEvent
	require.NoError(t, e.db.Raw("SELECT id, event_type, payload FROM outbox_events ORDER BY id").Scan(&events).Error)

	agg := reportservice.NewAggregator(reportrepository.NewAggregateRepository(e.db))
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

func createdEvent(id, account, category, amount int64) kafkax.Message {
	return kafkax.Message{
		Value: fmt.Appendf(nil, `{"user_id":1,"account_id":%d,"category_id":%d,"amount":%d,"occurred_at":"2026-12-01T00:00:00Z"}`,
			account, category, amount),
		Headers: map[string]string{"event_id": strconv.FormatInt(id, 10), "event_type": transactionmodel.EventTransactionCreated},
	}
}

func (e *env) countProcessed(t *testing.T) int64 {
	t.Helper()
	var n int64
	require.NoError(t, e.db.Raw("SELECT COUNT(*) FROM processed_events").Scan(&n).Error)
	return n
}

// Необработанное событие не должно считаться учтённым, иначе его нельзя будет повторить.
func TestAggregatorDB_FailedEventIsNotProcessed(t *testing.T) {
	e := newEnv(t)
	u := e.newUser(t, "a@b.com")
	agg := reportservice.NewAggregator(reportrepository.NewAggregateRepository(e.db))
	ctx := context.Background()

	err := agg.Handle(ctx, createdEvent(1, u.accountID+1000, u.categoryID, 100))
	require.ErrorIs(t, err, apperr.ErrAccountNotFound)
	require.Zero(t, e.countProcessed(t))

	require.NoError(t, agg.Handle(ctx, createdEvent(2, u.accountID, u.categoryID, math.MaxInt64)))
	err = agg.Handle(ctx, createdEvent(3, u.accountID, u.categoryID, 1)) // сумма не влезает в BIGINT
	require.ErrorIs(t, err, apperr.ErrStorageRejected)
	require.EqualValues(t, 1, e.countProcessed(t))
}

// Соединение обрывается посреди обработки, как при остановке базы. Повтор проходит, сумма не удваивается.
func TestAggregatorDB_ConnectionLost(t *testing.T) {
	e := newEnv(t)
	u := e.newUser(t, "a@b.com")
	agg := reportservice.NewAggregator(reportrepository.NewAggregateRepository(e.db))
	require.NoError(t, agg.Handle(context.Background(), createdEvent(1, u.accountID, u.categoryID, 100)))

	lock := e.db.Begin() // держим строку, чтобы обработка остановилась на ней
	require.NoError(t, lock.Exec("UPDATE monthly_totals SET total = total").Error)
	done := make(chan error, 1)
	go func() { done <- agg.Handle(context.Background(), createdEvent(2, u.accountID, u.categoryID, 50)) }()

	require.Eventually(t, func() bool {
		var killed int64
		err := e.db.Raw(`SELECT COUNT(pg_terminate_backend(pid)) FROM pg_stat_activity
			WHERE datname = current_database() AND wait_event_type = 'Lock' AND query LIKE 'INSERT INTO monthly_totals%'`).Scan(&killed).Error
		return err == nil && killed == 1
	}, 10*time.Second, 50*time.Millisecond)
	require.ErrorIs(t, <-done, apperr.ErrStorageUnavailable)
	require.NoError(t, lock.Rollback().Error)
	require.EqualValues(t, 1, e.countProcessed(t))

	require.NoError(t, agg.Handle(context.Background(), createdEvent(2, u.accountID, u.categoryID, 50)))
	var total int64
	require.NoError(t, e.db.Raw("SELECT SUM(total)::bigint FROM monthly_totals").Scan(&total).Error)
	require.EqualValues(t, 150, total)
}
