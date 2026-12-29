package rates

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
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
	c.backoff = time.Millisecond
	rate, err := c.Rate(context.Background(), "USD", "KZT")

	require.NoError(t, err)
	require.Equal(t, "1.00", rate)
	require.EqualValues(t, 3, calls.Load())
}
