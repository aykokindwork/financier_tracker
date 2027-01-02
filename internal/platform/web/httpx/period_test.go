package httpx

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/aykokindwork/financier_tracker/internal/platform/app/apperr"
)

func TestParseMoments(t *testing.T) {
	for name, tc := range map[string]struct {
		from, to, start, end string
		err                  error
	}{
		"пусто":                   {},
		"дни":                     {from: "2026-12-01", to: "2026-12-31", start: "2026-12-01T00:00:00Z", end: "2026-12-31T23:59:59.999999Z"},
		"один день":               {from: "2026-12-31", to: "2026-12-31", start: "2026-12-31T00:00:00Z", end: "2026-12-31T23:59:59.999999Z"},
		"високосный февраль":      {to: "2028-02-29", end: "2028-02-29T23:59:59.999999Z"},
		"точное время":            {from: "2026-12-01T05:00:00+05:00", to: "2026-12-31T10:00:00Z", start: "2026-12-01T00:00:00Z", end: "2026-12-31T10:00:00Z"},
		"полночь это не день":     {to: "2026-12-31T00:00:00Z", end: "2026-12-31T00:00:00Z"},
		"день и время вперемешку": {from: "2026-12-31", to: "2026-12-31T10:00:00Z", start: "2026-12-31T00:00:00Z", end: "2026-12-31T10:00:00Z"},
		"from позже to":           {from: "2026-12-02", to: "2026-12-01", err: apperr.ErrInvalidPeriod},
		"нет такого дня":          {from: "2026-02-30", err: apperr.ErrInvalidMoment},
		"мусор в to":              {to: "31.12.2026", err: apperr.ErrInvalidMoment},
	} {
		t.Run(name, func(t *testing.T) {
			start, end, err := ParseMoments(tc.from, tc.to)
			require.ErrorIs(t, err, tc.err)
			require.Equal(t, tc.start, utc(start))
			require.Equal(t, tc.end, utc(end))
		})
	}
}

func utc(t *time.Time) string {
	if t == nil {
		return ""
	}

	return t.UTC().Format(time.RFC3339Nano)
}
