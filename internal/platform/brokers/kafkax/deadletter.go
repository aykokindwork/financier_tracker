package kafkax

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/segmentio/kafka-go"

	"github.com/aykokindwork/financier_tracker/internal/platform/app/apperr"
)

// Dead-letter topic: сюда уходят события, которые не удалось обработать.
const dlqSuffix = ".dlq"

const (
	dlqPrefix       = "dlq_" // общее начало служебных заголовков
	headerTopic     = "dlq_topic"
	headerPartition = "dlq_partition"
	headerOffset    = "dlq_offset"
	headerGroup     = "dlq_group"
	headerCode      = "dlq_error_code"
	headerAttempts  = "dlq_attempts"
	headerFailedAt  = "dlq_failed_at"
	headerReplays   = "dlq_replays" // сколько раз возвращали, единственный переживает возврат
)

// deadLetters это место для необработанных событий. В тестах подменяется.
type deadLetters interface {
	Check(ctx context.Context) error
	Write(ctx context.Context, m kafka.Message) error
	Close() error
}

type dlqWriter struct {
	topic  string
	client *kafka.Client
	w      *kafka.Writer
}

func newDLQWriter(brokers []string, topic string) *dlqWriter {
	return &dlqWriter{topic: topic + dlqSuffix, client: newClient(brokers), w: newWriter(brokers)}
}

// newWriter пишет в топик, указанный в самом сообщении.
func newWriter(brokers []string) *kafka.Writer {
	return &kafka.Writer{
		Addr:         kafka.TCP(brokers...),
		Balancer:     &kafka.Hash{},
		RequiredAcks: kafka.RequireAll,
		BatchTimeout: 10 * time.Millisecond,
		MaxAttempts:  3, // дальше повторяет тот, кто вызвал
	}
}

// Check проверяет, что топик создан: лучше узнать об этом при запуске, а не при первой ошибке.
func (d *dlqWriter) Check(ctx context.Context) error {
	_, err := partitionsOf(ctx, d.client, d.topic)
	return err
}

func (d *dlqWriter) Write(ctx context.Context, m kafka.Message) error {
	m.Topic = d.topic
	return d.w.WriteMessages(ctx, m)
}

func (d *dlqWriter) Close() error {
	return d.w.Close()
}

// deadLetter собирает сообщение для DLQ: ключ, тело и заголовки без изменений плюс «записка».
func deadLetter(m kafka.Message, group string, cause error, attempts int, now time.Time) kafka.Message {
	headers := withoutNote(m.Headers)
	for _, h := range m.Headers {
		if h.Key == headerReplays {
			headers = append(headers, h)
		}
	}

	return kafka.Message{
		Key:   m.Key,
		Value: m.Value,
		Headers: append(headers,
			header(headerTopic, m.Topic),
			header(headerPartition, strconv.Itoa(m.Partition)),
			header(headerOffset, strconv.FormatInt(m.Offset, 10)),
			header(headerGroup, group),
			header(headerCode, errorCode(cause)),
			header(headerAttempts, strconv.Itoa(attempts)),
			header(headerFailedAt, now.UTC().Format(time.RFC3339)),
		),
	}
}

// errorCode: только код. В тексте чужой ошибки бывают данные.
func errorCode(err error) string {
	var ae *apperr.Error
	if errors.As(err, &ae) {
		return ae.Code
	}

	return "internal"
}

func header(key, value string) kafka.Header {
	return kafka.Header{Key: key, Value: []byte(value)}
}

// withoutNote возвращает копию заголовков без служебных dlq_*.
func withoutNote(headers []kafka.Header) []kafka.Header {
	var out []kafka.Header
	for _, h := range headers {
		if !strings.HasPrefix(h.Key, dlqPrefix) {
			out = append(out, h)
		}
	}

	return out
}
