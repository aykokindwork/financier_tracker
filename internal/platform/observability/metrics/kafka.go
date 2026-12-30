package metrics

import (
	"context"
	"sync"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"
)

// В метках только топик, партиция и вид результата. user_id и event_id сюда нельзя:
// каждое новое значение создаёт в Prometheus отдельный ряд.
var (
	ConsumerMessages = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "kafka_consumer_messages_total", Help: "Handled events: ok or moved to the dead-letter topic.",
	}, []string{"topic", "result"})

	ConsumerRetries = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "kafka_consumer_retries_total", Help: "Retries by failure kind.",
	}, []string{"topic", "reason"})

	ConsumerLag = promauto.NewGaugeVec(prometheus.GaugeOpts{
		Name: "kafka_consumer_lag", Help: "Events waiting to be handled.",
	}, []string{"topic", "partition"})

	OutboxUnpublished = promauto.NewGauge(prometheus.GaugeOpts{
		Name: "outbox_unpublished_events", Help: "Events not sent to Kafka yet.",
	})

	OutboxOldest = promauto.NewGauge(prometheus.GaugeOpts{
		Name: "outbox_oldest_unpublished_seconds", Help: "Age of the oldest event not sent to Kafka.",
	})
)

// ConsumerStuck считает возраст текущего события в момент запроса метрик,
// поэтому растёт, даже если обработчик завис.
var ConsumerStuck = &stuckCollector{
	desc: prometheus.NewDesc("kafka_consumer_stuck_seconds",
		"How long the current event is being handled, 0 when idle.", []string{"topic"}, nil),
	since: map[string]time.Time{},
}

func init() {
	prometheus.MustRegister(ConsumerStuck)
}

type stuckCollector struct {
	desc  *prometheus.Desc
	mu    sync.Mutex
	since map[string]time.Time // нулевое время: consumer свободен
}

func (c *stuckCollector) Idle(topic string) {
	c.set(topic, time.Time{})
}

func (c *stuckCollector) Busy(topic string) {
	c.set(topic, time.Now())
}

func (c *stuckCollector) set(topic string, t time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.since[topic] = t
}

// Seconds сколько времени обрабатывается текущее событие.
func (c *stuckCollector) Seconds(topic string) float64 {
	c.mu.Lock()
	defer c.mu.Unlock()
	return age(c.since[topic])
}

func (c *stuckCollector) Describe(ch chan<- *prometheus.Desc) {
	ch <- c.desc
}

func (c *stuckCollector) Collect(ch chan<- prometheus.Metric) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for topic, t := range c.since {
		ch <- prometheus.MustNewConstMetric(c.desc, prometheus.GaugeValue, age(t), topic)
	}
}

func age(t time.Time) float64 {
	if t.IsZero() {
		return 0
	}

	return time.Since(t).Seconds()
}

const (
	pollInterval = 15 * time.Second
	pollTimeout  = 5 * time.Second
)

// Poll сразу и потом раз в 15 секунд вызывает collect, пока не отменят ctx.
func Poll(ctx context.Context, collect func(context.Context)) {
	ticker := time.NewTicker(pollInterval)
	defer ticker.Stop()
	for {
		cctx, cancel := context.WithTimeout(ctx, pollTimeout)
		collect(cctx)
		cancel()

		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}
