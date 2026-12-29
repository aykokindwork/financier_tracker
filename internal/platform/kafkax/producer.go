package kafkax

import (
	"context"
	"time"

	"github.com/segmentio/kafka-go"
)

type Message struct {
	Key, Value []byte
	Headers    map[string]string
}

type Producer struct{ w *kafka.Writer }

func NewProducer(brokers []string, topic string) *Producer {
	return &Producer{w: &kafka.Writer{
		Addr:            kafka.TCP(brokers...),
		Topic:           topic,
		Balancer:        &kafka.Hash{},
		RequiredAcks:    kafka.RequireAll,
		BatchTimeout:    10 * time.Millisecond,
		MaxAttempts:     10,
		WriteBackoffMin: 100 * time.Millisecond,
		WriteBackoffMax: time.Second,
	}}
}

func (p *Producer) Publish(ctx context.Context, msgs []Message) error {
	out := make([]kafka.Message, len(msgs))
	for i, m := range msgs {
		out[i] = kafka.Message{
			Key:   m.Key,
			Value: m.Value,
		}
		for k, v := range m.Headers {
			out[i].Headers = append(out[i].Headers, kafka.Header{
				Key:   k,
				Value: []byte(v),
			})
		}
	}

	return p.w.WriteMessages(ctx, out...)
}

func (p *Producer) Close() error {
	return p.w.Close()
}
