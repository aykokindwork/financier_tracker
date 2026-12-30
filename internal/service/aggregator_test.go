package service

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/aykokindwork/financier_tracker/internal/model"
	"github.com/aykokindwork/financier_tracker/internal/platform/brokers/kafkax"
)

var day1 = time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)

type fakeAggregateRepo struct{ applied [][]model.TotalDelta }

func (f *fakeAggregateRepo) Apply(_ context.Context, _ int64, deltas []model.TotalDelta) error {
	f.applied = append(f.applied, deltas)
	return nil
}

func TestAggregator_EventTypes(t *testing.T) {
	const payload = `{"user_id":1,"account_id":2,"old_category_id":3,"category_id":4,"amount":500,"occurred_at":"2026-12-01T00:00:00Z"}`
	minus := model.TotalDelta{UserID: 1, AccountID: 2, CategoryID: 3, OccurredAt: day1, Amount: -500, Count: -1}
	plus := model.TotalDelta{UserID: 1, AccountID: 2, CategoryID: 4, OccurredAt: day1, Amount: 500, Count: 1}

	for name, tc := range map[string]struct {
		eventType, payload string
		want               [][]model.TotalDelta
	}{
		"created":          {"transaction.created", payload, [][]model.TotalDelta{{plus}}},
		"category changed": {"transaction.category_changed", payload, [][]model.TotalDelta{{minus, plus}}},
		"unknown type":     {"transaction.deleted", payload, nil},
		"no type":          {"", payload, nil},
		"bad payload":      {"transaction.created", "{", nil},
	} {
		t.Run(name, func(t *testing.T) {
			repo := &fakeAggregateRepo{}
			err := NewAggregator(repo).Handle(ctx, kafkax.Message{
				Value:   []byte(tc.payload),
				Headers: map[string]string{"event_id": "7", "event_type": tc.eventType},
			})
			require.NoError(t, err) // плохое сообщение не должно останавливать очередь
			require.Equal(t, tc.want, repo.applied)
		})
	}
}
