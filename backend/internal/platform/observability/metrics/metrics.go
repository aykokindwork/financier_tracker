package metrics

import (
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"
)

var (
	HTTPRequests = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "http_requests_total", Help: "HTTP requests.",
	}, []string{"method", "route", "status"})

	HTTPDuration = promauto.NewHistogramVec(prometheus.HistogramOpts{
		Name: "http_request_duration_seconds", Help: "HTTP request duration.",
		Buckets: []float64{.001, .005, .01, .025, .05, .1, .25, .5, 1, 2.5, 5},
	}, []string{"method", "route"})

	RateCalls = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "rates_calls_total", Help: "Calls to the rates service.",
	}, []string{"result"})

	RatesCache = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "rates_cache_total", Help: "Rates cache: fresh, refreshed, stale, miss or error.",
	}, []string{"result"})

	RatesBreakerOpen = promauto.NewGauge(prometheus.GaugeOpts{
		Name: "rates_breaker_open", Help: "1 if the circuit breaker did not allow normal traffic after the last call.",
	})
)
