package rates

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"time"

	"github.com/aykokindwork/financier_tracker/internal/platform/app/apperr"
	"github.com/aykokindwork/financier_tracker/internal/platform/app/backoff"
	"github.com/aykokindwork/financier_tracker/internal/platform/app/breaker"
	"github.com/aykokindwork/financier_tracker/internal/platform/observability/metrics"
	"go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"
)

type Client struct {
	baseURL  string
	http     *http.Client
	breaker  *breaker.Breaker
	attempts int
	backoff  backoff.Policy
}

func New(baseURL string, timeout time.Duration) *Client {
	return &Client{
		baseURL: baseURL,
		http: &http.Client{
			Timeout:   timeout,
			Transport: otelhttp.NewTransport(http.DefaultTransport),
		},
		breaker:  breaker.NewBreaker(5, 10*time.Second),
		attempts: 3,
		backoff:  backoff.Policy{Base: 100 * time.Millisecond, Max: time.Second},
	}
}

func (c *Client) Rate(ctx context.Context, from, to string) (string, error) {
	if !c.breaker.Allow() {
		metrics.RateCalls.WithLabelValues("open").Inc()
		return "", fmt.Errorf("%w: circuit open", apperr.ErrRateUnavailable)
	}

	rate, retryable, err := c.withRetry(ctx, from, to)
	switch {
	case ctx.Err() != nil:
		c.breaker.Cancel()
		return "", ctx.Err()
	case err != nil && retryable:
		c.breaker.Failure()
	default:
		c.breaker.Success() // 4xx тоже: сервис жив и отвечает
	}

	result := "ok"
	if err != nil {
		result = "error"
	}

	metrics.RateCalls.WithLabelValues(result).Inc()

	if err != nil {
		return "", fmt.Errorf("%w: %v", apperr.ErrRateUnavailable, err)
	}

	return rate, nil
}

func (c *Client) withRetry(ctx context.Context, from, to string) (string, bool, error) {
	for attempt := 1; ; attempt++ {
		rate, retryable, err := c.fetch(ctx, from, to)
		if err == nil || !retryable || attempt == c.attempts {
			return rate, retryable, err
		}

		if err := c.backoff.Wait(ctx, attempt); err != nil {
			return "", false, err
		}
	}
}

// fetch это одна попытка. Второй результат: есть ли смысл повторять.
func (c *Client) fetch(ctx context.Context, from, to string) (string, bool, error) {
	q := url.Values{
		"from": {from},
		"to":   {to},
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+"/rate?"+q.Encode(), nil)
	if err != nil {
		return "", false, err
	}

	res, err := c.http.Do(req)
	if err != nil {
		return "", true, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		retry := res.StatusCode >= 500 || res.StatusCode == http.StatusTooManyRequests
		return "", retry, fmt.Errorf("status %d", res.StatusCode)
	}

	var body struct {
		Rate string `json:"rate"`
	}
	if err := json.NewDecoder(res.Body).Decode(&body); err != nil {
		return "", true, err
	}

	return body.Rate, false, nil
}
