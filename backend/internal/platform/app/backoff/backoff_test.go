package backoff

import (
	"context"
	"math"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/require"
)

func TestDelay(t *testing.T) {
	p := Policy{Base: 200 * time.Millisecond, Max: 30 * time.Second}
	tests := []struct {
		attempt int
		full    time.Duration // пауза до jitter
	}{
		{1, 200 * time.Millisecond},
		{2, 400 * time.Millisecond},
		{3, 800 * time.Millisecond},
		{5, 3200 * time.Millisecond},
		{8, 25600 * time.Millisecond},
		{9, 30 * time.Second},
		{1000, 30 * time.Second},
		{math.MaxInt, 30 * time.Second},
	}
	for _, tt := range tests {
		seen := map[time.Duration]bool{}
		for range 1000 {
			d := p.Delay(tt.attempt)
			require.GreaterOrEqual(t, d, tt.full/2, "attempt %d", tt.attempt)
			require.LessOrEqual(t, d, tt.full, "attempt %d", tt.attempt)
			seen[d] = true
		}

		require.Greater(t, len(seen), 1, "attempt %d: no jitter", tt.attempt)
	}
}

func TestAtMax(t *testing.T) {
	p := Policy{Base: 200 * time.Millisecond, Max: 30 * time.Second}
	require.False(t, p.AtMax(8))
	require.True(t, p.AtMax(9))
	require.True(t, p.AtMax(1000))
}

func TestDelay_ZeroPolicyDoesNotPanic(t *testing.T) {
	require.Zero(t, Policy{}.Delay(1))
}

// Внутри synctest время ненастоящее: 30 секунд проходят мгновенно.
func TestWait(t *testing.T) {
	p := Policy{Base: 200 * time.Millisecond, Max: 30 * time.Second}

	synctest.Test(t, func(t *testing.T) {
		start := time.Now()
		require.NoError(t, p.Wait(t.Context(), 100))
		require.GreaterOrEqual(t, time.Since(start), 15*time.Second)
		require.LessOrEqual(t, time.Since(start), 30*time.Second)
	})

	synctest.Test(t, func(t *testing.T) {
		start := time.Now()
		ctx, cancel := context.WithTimeout(t.Context(), time.Second)
		defer cancel()
		require.ErrorIs(t, p.Wait(ctx, 100), context.DeadlineExceeded)
		require.Equal(t, time.Second, time.Since(start)) // паузу не дожидаемся
	})
}
