package service

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/aykokindwork/financier_tracker/internal/features/budget/model"
	"github.com/aykokindwork/financier_tracker/internal/platform/app/apperr"
	"github.com/aykokindwork/financier_tracker/internal/platform/brokers/kafkax"
)

type check struct {
	user, category int64
	month          string
}

type fakeAlertRepo struct {
	checks      []check
	hasDeadline bool
}

func (f *fakeAlertRepo) AlertIfExceeded(ctx context.Context, userID, categoryID int64, month time.Time) (bool, error) {
	_, f.hasDeadline = ctx.Deadline()
	f.checks = append(f.checks, check{userID, categoryID, month.Format(time.DateOnly)})
	return true, nil
}

func (f *fakeAlertRepo) ListByUserID(context.Context, int64) ([]model.Alert, error) { return nil, nil }

func TestAlert_WhichEventsAreChecked(t *testing.T) {
	now := time.Date(2027, 1, 31, 23, 0, 0, 0, time.UTC)
	op := func(category, kind, at string) string {
		return `{"user_id":1,"category_id":` + category + `,"kind":"` + kind + `","amount":4590,"occurred_at":"` + at + `"}`
	}
	january := op("4", "expense", "2027-01-01T00:00:00Z")
	december := op("3", "expense", "2026-12-31T23:59:59Z")
	want := []check{{1, 4, "2027-01-01"}}

	for name, tc := range map[string]struct {
		eventType, payload string
		want               []check
		err                error
	}{
		"created":                 {"transaction.created", january, want, nil},
		"category changed":        {"transaction.category_changed", january, want, nil},
		"moved to this month":     {"transaction.updated", `{"old":` + december + `,"new":` + january + `}`, want, nil},
		"moved to previous month": {"transaction.updated", `{"old":` + january + `,"new":` + december + `}`, nil, nil},
		"deleted":                 {"transaction.deleted", january, nil, nil},
		"old month":               {"transaction.created", december, nil, nil},
		"next month":              {"transaction.created", op("4", "expense", "2027-02-01T00:00:00Z"), nil, nil},
		"income":                  {"transaction.created", op("4", "income", "2027-01-01T00:00:00Z"), nil, nil},
		"unknown type":            {"transaction.exploded", january, nil, apperr.ErrEventUnknownType},
		"bad payload":             {"transaction.created", `{"amount":4590.25}`, nil, apperr.ErrEventInvalid},
	} {
		t.Run(name, func(t *testing.T) {
			repo := &fakeAlertRepo{}
			s := NewAlertService(repo)
			s.now = func() time.Time { return now }
			err := s.Handle(context.Background(), kafkax.Message{
				Value:   []byte(tc.payload),
				Headers: map[string]string{"event_type": tc.eventType},
			})
			require.ErrorIs(t, err, tc.err)
			require.Equal(t, tc.want, repo.checks)
			require.Equal(t, tc.want != nil, repo.hasDeadline)
			if err != nil {
				require.NotContains(t, err.Error(), "4590") // ошибка уходит в лог, суммам там не место
			}
		})
	}
}
