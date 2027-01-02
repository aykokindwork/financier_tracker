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

func serve(t *testing.T, status int, body string) (*Client, *atomic.Int32) {
	t.Helper()
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls.Add(1)
		w.WriteHeader(status)
		fmt.Fprint(w, body)
	}))
	t.Cleanup(srv.Close)
	c := New(srv.URL, time.Second)
	c.backoff.Base = time.Millisecond
	return c, &calls
}

// Непонятный курс это сбой сервиса, а не курс: в деньги он попасть не должен.
func TestClientRejectsBadRates(t *testing.T) {
	for _, rate := range []string{"", "abc", "0", "0.00", "-5", "1/3", "1e9", "NaN", "Inf", "1,5", " 1", "1234567890123", "0x10"} {
		c, calls := serve(t, http.StatusOK, fmt.Sprintf(`{"rate":%q}`, rate))
		_, err := c.Rate(context.Background(), "USD", "KZT")
		require.ErrorIs(t, err, apperr.ErrRateUnavailable, rate)
		require.EqualValues(t, 3, calls.Load(), rate)

		c, _ = serve(t, http.StatusOK, fmt.Sprintf(`{"base":"KZT","days":{"2026-12-01":{"USD":%q}},"missing":[]}`, rate))
		_, err = c.Table(context.Background(), time.Now(), time.Now())
		require.ErrorIs(t, err, apperr.ErrRateUnavailable, rate)
	}
}

// Нет такой валюты: не повторяем, breaker не открываем.
func TestClientUnknownCurrency(t *testing.T) {
	c, calls := serve(t, http.StatusNotFound, `{"error":{"code":"rate_unknown_currency","message":"x"}}`)
	for i := range 10 {
		_, err := c.Rate(context.Background(), "ZZZ", "KZT")
		require.ErrorIs(t, err, apperr.ErrRateUnknown)
		require.EqualValues(t, i+1, calls.Load())
	}

	// 404 от неверного адреса это не «нет валюты».
	c, _ = serve(t, http.StatusNotFound, "404 page not found")
	_, err := c.Rate(context.Background(), "USD", "KZT")
	require.ErrorIs(t, err, apperr.ErrRateUnavailable)
}

func TestClientTable(t *testing.T) {
	c, _ := serve(t, http.StatusOK, `{"base":"KZT","days":{"2026-12-01":{"USD":"456.94","UZS":"0.0374"}},"missing":["2026-12-02"]}`)
	table, err := c.Table(context.Background(), time.Now(), time.Now())
	require.NoError(t, err)
	require.False(t, table.Complete)
	v, ok := table.Unit("2026-12-01", "UZS")
	require.True(t, ok)
	require.Equal(t, "187/5000", v.String()) // ровно 0.0374
	_, ok = table.Unit("2026-12-01", "ZZZ")
	require.False(t, ok)
	v, ok = table.Unit("2026-12-02", "KZT")
	require.True(t, ok)
	require.Equal(t, "1/1", v.String())

	for _, body := range []string{"", "{}", "[]", `{"base":"KZT"}`, `{"days":{}}`} {
		c, _ := serve(t, http.StatusOK, body)
		_, err := c.Table(context.Background(), time.Now(), time.Now())
		require.ErrorIs(t, err, apperr.ErrRateUnavailable, body)
	}
}
