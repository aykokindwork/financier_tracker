package kafkax

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/aykokindwork/financier_tracker/internal/platform/app/backoff"
	"github.com/aykokindwork/financier_tracker/internal/platform/observability/metrics"
	"github.com/aykokindwork/financier_tracker/internal/platform/observability/tracing"
	"github.com/segmentio/kafka-go"
	"go.opentelemetry.io/otel/attribute"
)

const (
	maxUnknown = 10 // столько раз пробуем при непонятной ошибке, это 40–80 секунд
	// Сколько Kafka держит запрос, если новых сообщений нет. Закрытие читателя ждёт
	// этот ответ, а по умолчанию это 10 секунд.
	maxWait     = time.Second
	logInterval = time.Minute // не чаще пишем в лог, когда пауза перестала расти
)

// Чем закончилась обработка: метка в метриках и атрибут в трейсе.
const (
	resultOK      = "ok"
	resultDLQ     = "dlq"
	resultStopped = "stopped" // приложение остановили, событие придёт снова
)

type Handler func(context.Context, Message) error

// reader это часть kafka.Reader, которой мы пользуемся. В тестах подменяется.
type reader interface {
	FetchMessage(ctx context.Context) (kafka.Message, error)
	CommitMessages(ctx context.Context, msgs ...kafka.Message) error
	Close() error
}

type Consumer struct {
	r     reader
	dlq   deadLetters
	topic string
	group string
	retry backoff.Policy
}

// NewConsumer читает topic. Необработанные события уходят в топик с тем же именем и концовкой .dlq.
func NewConsumer(brokers []string, topic, group string) *Consumer {
	return newConsumer(kafka.NewReader(kafka.ReaderConfig{
		Brokers:     brokers,
		Topic:       topic,
		GroupID:     group,
		StartOffset: kafka.FirstOffset,
		MaxWait:     maxWait,
	}), newDLQWriter(brokers, topic), topic, group)
}

func newConsumer(r reader, dlq deadLetters, topic, group string) *Consumer {
	// Счётчики начинаем с нуля: иначе Prometheus не заметит самое первое событие в DLQ.
	metrics.ConsumerMessages.WithLabelValues(topic, group, resultOK)
	metrics.ConsumerMessages.WithLabelValues(topic, group, resultDLQ)
	metrics.ConsumerStuck.Idle(topic, group)
	return &Consumer{
		r:     r,
		dlq:   dlq,
		topic: topic,
		group: group,
		retry: backoff.Policy{
			Base: 200 * time.Millisecond,
			Max:  30 * time.Second,
		},
	}
}

// Run читает и обрабатывает сообщения по одному, пока не отменят ctx.
func (c *Consumer) Run(ctx context.Context, handle Handler) {
	if err := c.dlq.Check(ctx); err != nil && ctx.Err() == nil {
		slog.Error("dead-letter topic is not ready, create it with: make kafka-topic", "topic", c.topic+dlqSuffix, "err", err)
	}

	fetchFails := 0
	for {
		m, err := c.r.FetchMessage(ctx)
		if ctx.Err() != nil {
			return
		}

		if err != nil {
			slog.Error("kafka fetch", "err", err)
			fetchFails++
			if c.retry.Wait(ctx, fetchFails) != nil {
				return
			}

			continue
		}

		fetchFails = 0
		if !c.consume(ctx, m, handle) {
			return // не подтверждаем: после запуска событие придёт снова
		}

		if err := c.r.CommitMessages(ctx, m); err != nil && ctx.Err() == nil {
			slog.Error("kafka commit", "err", err)
		}
	}
}

// consume доводит одно событие до конца: оно обработано или лежит в DLQ.
// false: приложение останавливают, подтверждать событие нельзя.
func (c *Consumer) consume(ctx context.Context, m kafka.Message, handle Handler) bool {
	metrics.ConsumerStuck.Busy(c.topic, c.group)
	defer metrics.ConsumerStuck.Idle(c.topic, c.group)

	msg := toMessage(m)
	hctx, end := tracing.Continue(ctx, msg.Headers["traceparent"], "kafka.consume")
	attempts, err := c.process(hctx, m, msg, handle)
	result := resultOK
	if err != nil {
		result = resultDLQ
		if ctx.Err() != nil || !c.moveToDLQ(ctx, m, err, attempts) {
			result = resultStopped
		}
	}

	end(err, attribute.Int("attempts", attempts), attribute.String("result", result))
	if result == resultStopped {
		return false
	}

	metrics.ConsumerMessages.WithLabelValues(c.topic, c.group, result).Inc()
	return true
}

// moveToDLQ пишет событие в DLQ, пока не получится. Лучше стоять, чем потерять событие.
// false: отменён ctx, событие не записано.
func (c *Consumer) moveToDLQ(ctx context.Context, m kafka.Message, cause error, attempts int) bool {
	letter := deadLetter(m, c.group, cause, attempts, time.Now())
	for attempt := 1; ; attempt++ {
		err := c.dlq.Write(ctx, letter)
		if err == nil {
			slog.Error("kafka event moved to dlq", append(position(m), "attempts", attempts, "kind", classify(cause), "err", cause)...)
			return true
		}

		slog.Error("kafka dlq write", append(position(m), "attempt", attempt, "err", err)...)
		if c.retry.Wait(ctx, attempt) != nil {
			return false
		}
	}
}

// process повторяет обработку, пока в этом есть смысл, и возвращает число попыток.
// Ошибка значит, что событие не обработано: либо повторять бесполезно, либо отменён ctx.
func (c *Consumer) process(ctx context.Context, m kafka.Message, msg Message, handle Handler) (int, error) {
	unknowns := 0 // считаем отдельно: долгий простой базы не должен съедать эти попытки
	var logged time.Time
	for attempt := 1; ; attempt++ {
		err := handle(ctx, msg)
		if err == nil {
			if attempt > 1 {
				slog.Info("kafka event handled after retries", append(position(m), "attempts", attempt)...)
			}

			return attempt, nil
		}

		if ctx.Err() != nil {
			return attempt, err
		}

		kind := classify(err)
		if kind == unknown {
			unknowns++
		}

		if kind == permanent || unknowns == maxUnknown {
			return attempt, err
		}

		metrics.ConsumerRetries.WithLabelValues(c.topic, c.group, string(kind)).Inc()

		// Пока паузы растут, пишем каждую. На потолке не чаще logInterval.
		if !c.retry.AtMax(attempt-1) || time.Since(logged) >= logInterval {
			logged = time.Now()
			slog.Warn("kafka event retry", append(position(m), "attempt", attempt, "kind", kind, "err", err)...)
		}

		if c.retry.Wait(ctx, attempt) != nil {
			return attempt, err
		}
	}
}

func (c *Consumer) Close() error {
	return errors.Join(c.r.Close(), c.dlq.Close())
}

func toMessage(m kafka.Message) Message {
	msg := Message{
		Key:     m.Key,
		Value:   m.Value,
		Headers: map[string]string{},
	}
	for _, h := range m.Headers {
		msg.Headers[h.Key] = string(h.Value)
	}

	return msg
}

// position указывает, где лежит событие. Тело в лог не пишем: там суммы.
func position(m kafka.Message) []any {
	return []any{"topic", m.Topic, "partition", m.Partition, "offset", m.Offset}
}
