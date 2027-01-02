//go:build integration

package integration_test

import (
	"context"
	"io"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	outboxmodel "github.com/aykokindwork/financier_tracker/internal/features/outbox/model"
	outboxrepository "github.com/aykokindwork/financier_tracker/internal/features/outbox/repository"
)

func TestRelayDB_SkipLockedAndRetry(t *testing.T) {
	e := newEnv(t)
	require.NoError(t, e.db.Exec(`INSERT INTO outbox_events (event_type, user_id, payload)
		SELECT 'x', 1, '{}' FROM generate_series(1, 20)`).Error)
	repo := outboxrepository.NewOutboxRepository(e.db)

	// ошибка отправки: ничего не помечено
	_, err := repo.ProcessBatch(context.Background(), 20, func([]outboxmodel.OutboxEvent) error { return io.ErrUnexpectedEOF })
	require.ErrorIs(t, err, io.ErrUnexpectedEOF)

	taken := make(chan []outboxmodel.OutboxEvent, 1)
	release := make(chan struct{})
	done := make(chan error, 1)
	var once sync.Once
	unlock := func() { once.Do(func() { close(release) }) }
	defer unlock()

	go func() {
		_, err := repo.ProcessBatch(context.Background(), 10, func(ev []outboxmodel.OutboxEvent) error {
			taken <- ev
			<-release
			return nil
		})
		done <- err
	}()
	first := <-taken

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	var second []outboxmodel.OutboxEvent
	n, err := repo.ProcessBatch(ctx, 20, func(ev []outboxmodel.OutboxEvent) error {
		second = ev
		return nil
	})
	require.NoError(t, err) // не ждал чужую блокировку
	require.Equal(t, 10, n)
	require.Greater(t, second[0].ID, first[9].ID)

	unlock()
	require.NoError(t, <-done)
}
