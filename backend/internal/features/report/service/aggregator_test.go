package service

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/aykokindwork/financier_tracker/internal/features/report/model"
	"github.com/aykokindwork/financier_tracker/internal/platform/app/apperr"
	"github.com/aykokindwork/financier_tracker/internal/platform/brokers/kafkax"
)

var ctx = context.Background()

var day1 = time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)

type fakeAggregateRepo struct {
	applied     [][]model.TotalDelta
	hasDeadline bool
}

func (f *fakeAggregateRepo) Apply(ctx context.Context, _ int64, deltas []model.TotalDelta) error {
	_, f.hasDeadline = ctx.Deadline()
	f.applied = append(f.applied, deltas)
	return nil
}

func TestAggregator_EventTypes(t *testing.T) {
	const payload = `{"user_id":1,"account_id":2,"old_category_id":3,"category_id":4,"amount":500,"occurred_at":"2026-12-01T00:00:00Z"}`
	minus := model.TotalDelta{UserID: 1, AccountID: 2, CategoryID: 3, OccurredAt: day1, Amount: -500, Count: -1}
	plus := model.TotalDelta{UserID: 1, AccountID: 2, CategoryID: 4, OccurredAt: day1, Amount: 500, Count: 1}

	gone := model.TotalDelta{UserID: 1, AccountID: 2, CategoryID: 4, OccurredAt: day1, Amount: -500, Count: -1}
	const updated = `{"old":{"user_id":1,"account_id":2,"category_id":3,"amount":500,"occurred_at":"2026-12-01T00:00:00Z"},
		"new":{"user_id":1,"account_id":2,"category_id":4,"amount":70,"occurred_at":"2027-01-01T00:00:00Z"}}`
	moved := model.TotalDelta{UserID: 1, AccountID: 2, CategoryID: 4, OccurredAt: day1.AddDate(0, 1, 0), Amount: 70, Count: 1}

	for name, tc := range map[string]struct {
		eventType, payload string
		want               [][]model.TotalDelta
		err                error
	}{
		"created":          {"transaction.created", payload, [][]model.TotalDelta{{plus}}, nil},
		"category changed": {"transaction.category_changed", payload, [][]model.TotalDelta{{minus, plus}}, nil},
		"deleted":          {"transaction.deleted", payload, [][]model.TotalDelta{{gone}}, nil},
		"updated":          {"transaction.updated", updated, [][]model.TotalDelta{{minus, moved}}, nil},
		"unknown type":     {"transaction.exploded", payload, nil, apperr.ErrEventUnknownType},
		"no type":          {"", payload, nil, apperr.ErrEventUnknownType},
		"bad payload":      {"transaction.created", "{", nil, apperr.ErrEventInvalid},
		"no user":          {"transaction.created", "{}", nil, apperr.ErrEventInvalid},
	} {
		t.Run(name, func(t *testing.T) {
			repo := &fakeAggregateRepo{}
			err := NewAggregator(repo).Handle(ctx, kafkax.Message{
				Value:   []byte(tc.payload),
				Headers: map[string]string{"event_id": "7", "event_type": tc.eventType},
			})
			require.ErrorIs(t, err, tc.err)
			require.Equal(t, tc.want, repo.applied)
			require.Equal(t, tc.err == nil, repo.hasDeadline) // базу ждём не вечно
		})
	}
}

func TestAggregator_BadEventID(t *testing.T) {
	repo := &fakeAggregateRepo{}
	err := NewAggregator(repo).Handle(ctx, kafkax.Message{Value: []byte("{}"), Headers: map[string]string{"event_type": "transaction.created"}})
	require.ErrorIs(t, err, apperr.ErrEventInvalid)
	require.Empty(t, repo.applied)
}

// Ошибка уходит в лог и в трейс, а в теле события суммы.
func TestAggregator_ErrorHidesPayload(t *testing.T) {
	err := NewAggregator(&fakeAggregateRepo{}).Handle(ctx, kafkax.Message{
		Value:   []byte(`{"amount":4590.25}`),
		Headers: map[string]string{"event_id": "7", "event_type": "transaction.created"},
	})
	require.ErrorIs(t, err, apperr.ErrEventInvalid)
	require.NotContains(t, err.Error(), "4590")
}
