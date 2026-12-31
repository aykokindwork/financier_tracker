package ratelimit

import (
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/require"
)

func take(l *Limiter, key string) bool {
	_, ok := l.Take(key)
	return ok
}

func TestLimiter_TokensComeBack(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		l := New(2, time.Minute)
		require.True(t, take(l, "a"))
		require.True(t, take(l, "a"))
		wait, ok := l.Take("a")
		require.False(t, ok)
		require.Equal(t, time.Minute, wait)
		require.True(t, take(l, "b")) // у другого ключа своё ведро

		time.Sleep(20 * time.Second)
		wait, _ = l.Take("a") // отказ не отодвигает срок
		require.InDelta(t, 40*time.Second, wait, float64(time.Millisecond))

		time.Sleep(41 * time.Second)
		require.True(t, take(l, "a"))
		require.False(t, take(l, "a"))

		time.Sleep(24 * time.Hour) // больше размера не накопится
		require.True(t, take(l, "a"))
		require.True(t, take(l, "a"))
		require.False(t, take(l, "a"))
	})
}

func TestLimiter_ReturnAndReset(t *testing.T) {
	l := New(2, time.Hour)
	l.Return("a") // полное ведро не переполняется
	require.True(t, take(l, "a"))
	require.True(t, take(l, "a"))
	require.False(t, take(l, "a"))

	l.Return("a")
	require.True(t, take(l, "a"))
	require.False(t, take(l, "a"))

	l.Reset("a")
	require.True(t, take(l, "a"))
	require.True(t, take(l, "a"))
}

func TestLimiter_Concurrent(t *testing.T) {
	l := New(5, time.Hour)
	var passed atomic.Int32
	var wg sync.WaitGroup
	for range 100 {
		wg.Go(func() {
			if take(l, "a") {
				passed.Add(1)
			}
		})
	}

	wg.Wait()
	require.EqualValues(t, 5, passed.Load())
}

func TestLimiter_ForgetsFullBuckets(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		l := New(2, time.Minute)
		for _, key := range []string{"a", "b", "c"} {
			take(l, key)
		}

		time.Sleep(2 * time.Minute)
		take(l, "d")
		require.Len(t, l.buckets, 1)
	})
}
