package rates

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/aykokindwork/financier_tracker/internal/platform/app/apperr"
	"github.com/stretchr/testify/require"
)

func TestClientTimeout(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-r.Context().Done():
		case <-time.After(time.Second):
		}
	}))
	defer srv.Close()

	start := time.Now()

	c := New(srv.URL, 50*time.Millisecond)
	c.attempts = 1
	_, err := c.Rate(context.Background(), "USD", "KZT")

	require.ErrorIs(t, err, apperr.ErrRateUnavailable)
	require.Less(t, time.Since(start), 500*time.Millisecond)
}

func TestClientRetries(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if calls.Add(1) < 3 {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}

		fmt.Fprint(w, `{"rate":"1.00"}`)
	}))
	defer srv.Close()

	c := New(srv.URL, time.Second)
	c.backoff.Base = time.Millisecond
	rate, err := c.Rate(context.Background(), "USD", "KZT")

	require.NoError(t, err)
	require.Equal(t, "1.00", rate)
	require.EqualValues(t, 3, calls.Load())
}

type transportFunc func(*http.Request) (*http.Response, error)

func (f transportFunc) RoundTrip(r *http.Request) (*http.Response, error) {
	return f(r)
}

// Паузы между попытками: 100 и 200 мс, минус до половины на jitter.
// Внутри synctest время ненастоящее, поэтому тест не ждёт.
func TestClientPauses(t *testing.T) {
	for range 20 {
		synctest.Test(t, func(t *testing.T) {
			var calls []time.Time
			c := New("http://rates.test", time.Second)
			c.http.Transport = transportFunc(func(*http.Request) (*http.Response, error) {
				calls = append(calls, time.Now())
				return nil, errors.New("connection refused")
			})

			_, err := c.Rate(t.Context(), "USD", "KZT")
			require.ErrorIs(t, err, apperr.ErrRateUnavailable)
			require.Len(t, calls, 3)

			first, second := calls[1].Sub(calls[0]), calls[2].Sub(calls[1])
			require.GreaterOrEqual(t, first, 50*time.Millisecond)
			require.LessOrEqual(t, first, 100*time.Millisecond)
			require.GreaterOrEqual(t, second, 100*time.Millisecond)
			require.LessOrEqual(t, second, 200*time.Millisecond)
		})
	}
}

func TestClientCancelDuringPause(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		calls := 0
		c := New("http://rates.test", time.Second)
		c.http.Transport = transportFunc(func(*http.Request) (*http.Response, error) {
			calls++
			return nil, errors.New("connection refused")
		})

		start := time.Now()
		ctx, cancel := context.WithTimeout(t.Context(), 10*time.Millisecond)
		defer cancel()
		_, err := c.Rate(ctx, "USD", "KZT")

		require.ErrorIs(t, err, context.DeadlineExceeded)
		require.Equal(t, 1, calls)
		require.Equal(t, 10*time.Millisecond, time.Since(start))
	})
}
