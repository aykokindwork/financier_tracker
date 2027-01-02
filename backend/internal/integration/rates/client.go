package rates

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"net/url"
	"regexp"
	"time"

	"go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"

	ratemodel "github.com/aykokindwork/financier_tracker/internal/features/rate/model"
	"github.com/aykokindwork/financier_tracker/internal/platform/app/apperr"
	"github.com/aykokindwork/financier_tracker/internal/platform/app/backoff"
	"github.com/aykokindwork/financier_tracker/internal/platform/app/breaker"
	"github.com/aykokindwork/financier_tracker/internal/platform/observability/metrics"
)

const maxReply = 2 << 20 // месяц курсов это десятки килобайт

// valueRe: обычное десятичное число. big.Rat сам понимает и 1/3, и 1e9, такое нам не нужно.
var valueRe = regexp.MustCompile(`^[0-9]{1,12}(\.[0-9]{1,12})?$`)

// Client ходит в сервис rates по HTTP.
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

// Rate возвращает последний известный курс пары.
func (c *Client) Rate(ctx context.Context, from, to string) (string, error) {
	var body struct {
		Rate string `json:"rate"`
	}
	err := c.call(ctx, "/rate", url.Values{"from": {from}, "to": {to}}, func(raw []byte) error {
		if err := json.Unmarshal(raw, &body); err != nil {
			return err
		}

		_, err := parseValue(body.Rate)
		return err
	})
	if err != nil {
		return "", err
	}

	return body.Rate, nil
}

// Table возвращает курсы всех валют за период, не больше 40 дней.
func (c *Client) Table(ctx context.Context, from, to time.Time) (ratemodel.RateTable, error) {
	var table ratemodel.RateTable
	q := url.Values{"from": {from.Format(ratemodel.DayLayout)}, "to": {to.Format(ratemodel.DayLayout)}}
	err := c.call(ctx, "/rates", q, func(raw []byte) (err error) {
		table, err = parseTable(raw)
		return err
	})
	return table, err
}

func parseTable(raw []byte) (ratemodel.RateTable, error) {
	var body struct {
		Base    string                       `json:"base"`
		Days    map[string]map[string]string `json:"days"`
		Missing []string                     `json:"missing"`
	}
	if err := json.Unmarshal(raw, &body); err != nil {
		return ratemodel.RateTable{}, err
	}

	if body.Base == "" || body.Days == nil {
		return ratemodel.RateTable{}, fmt.Errorf("%w: no base or days in reply", apperr.ErrRateUnavailable)
	}

	table := ratemodel.RateTable{Base: body.Base, Days: map[string]map[string]*big.Rat{}, Complete: len(body.Missing) == 0}
	for day, rates := range body.Days {
		table.Days[day] = make(map[string]*big.Rat, len(rates))
		for code, s := range rates {
			value, err := parseValue(s)
			if err != nil {
				return ratemodel.RateTable{}, fmt.Errorf("%s %s: %w", day, code, err)
			}

			table.Days[day][code] = value
		}
	}

	return table, nil
}

func parseValue(s string) (*big.Rat, error) {
	if valueRe.MatchString(s) {
		if v, ok := new(big.Rat).SetString(s); ok && v.Sign() > 0 {
			return v, nil
		}
	}

	return nil, fmt.Errorf("%w: bad rate %q", apperr.ErrRateUnavailable, s)
}

// call делает запрос с повторами и circuit breaker. parse проверяет ответ: непонятный ответ это сбой сервиса.
func (c *Client) call(ctx context.Context, path string, q url.Values, parse func([]byte) error) error {
	defer func() { metrics.RatesBreakerOpen.Set(boolGauge(c.breaker.IsOpen())) }()
	if !c.breaker.Allow() {
		metrics.RateCalls.WithLabelValues("open").Inc()
		return fmt.Errorf("%w: circuit open", apperr.ErrRateUnavailable)
	}

	retryable, err := c.withRetry(ctx, path, q, parse)
	switch {
	case ctx.Err() != nil:
		c.breaker.Cancel()
		return ctx.Err()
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
	if err == nil || errors.Is(err, apperr.ErrRateUnknown) {
		return err
	}

	return fmt.Errorf("%w: %v", apperr.ErrRateUnavailable, err)
}

func (c *Client) withRetry(ctx context.Context, path string, q url.Values, parse func([]byte) error) (bool, error) {
	for attempt := 1; ; attempt++ {
		retryable, err := c.fetch(ctx, path, q, parse)
		if err == nil || !retryable || attempt == c.attempts {
			return retryable, err
		}

		if err := c.backoff.Wait(ctx, attempt); err != nil {
			return false, err
		}
	}
}

// fetch это одна попытка. Первый результат: есть ли смысл повторять.
func (c *Client) fetch(ctx context.Context, path string, q url.Values, parse func([]byte) error) (bool, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+path+"?"+q.Encode(), nil)
	if err != nil {
		return false, err
	}

	res, err := c.http.Do(req)
	if err != nil {
		return true, err
	}
	defer res.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(res.Body, maxReply))
	if err != nil {
		return true, err
	}

	if res.StatusCode == http.StatusNotFound && errorCode(raw) == apperr.ErrRateUnknown.Code {
		return false, apperr.ErrRateUnknown
	}

	if res.StatusCode != http.StatusOK {
		retry := res.StatusCode >= 500 || res.StatusCode == http.StatusTooManyRequests
		return retry, fmt.Errorf("status %d", res.StatusCode)
	}

	if err := parse(raw); err != nil {
		return true, err
	}

	return false, nil
}

// errorCode: 404 бывает и от неверного адреса, поэтому смотрим на код в теле.
func errorCode(raw []byte) string {
	var body struct {
		Error struct {
			Code string `json:"code"`
		} `json:"error"`
	}
	_ = json.Unmarshal(raw, &body) // не JSON: кода нет
	return body.Error.Code
}

func boolGauge(b bool) float64 {
	if b {
		return 1
	}

	return 0
}
