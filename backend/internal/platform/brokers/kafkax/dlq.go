package kafkax

import (
	"context"
	"log/slog"
	"strconv"
	"strings"

	"github.com/segmentio/kafka-go"

	"github.com/aykokindwork/financier_tracker/internal/platform/app/apperr"
)

const (
	replayGroup = "dlq-replay" // от её имени помним, что уже вернули
	maxReplays  = 3
)

// DLQ показывает и возвращает события из dead-letter topic. Нужна команде cmd/dlq.
type DLQ struct {
	brokers []string
	topic   string
	source  string // топик, откуда события пришли
	client  *kafka.Client
}

// DeadLetter описывает событие без его тела: там суммы.
type DeadLetter struct {
	Partition int
	Offset    int64
	FailedAt  string
	Code      string
	Group     string
	Attempts  string
	Replays   int
}

type ReplayResult struct {
	Sent    int
	Skipped int // уже возвращали maxReplays раз
}

func NewDLQ(brokers []string, topic string) (*DLQ, error) {
	source, ok := strings.CutSuffix(topic, dlqSuffix)
	if !ok || source == "" {
		return nil, apperr.ErrDLQTopic
	}

	return &DLQ{brokers: brokers, topic: topic, source: source, client: newClient(brokers)}, nil
}

// List показывает события, которые ждут возврата. Ничего не меняет.
func (d *DLQ) List(ctx context.Context) ([]DeadLetter, error) {
	var out []DeadLetter
	err := d.each(ctx, func(m kafka.Message) error {
		h := toMessage(m).Headers
		out = append(out, DeadLetter{
			Partition: m.Partition,
			Offset:    m.Offset,
			FailedAt:  h[headerFailedAt],
			Code:      h[headerCode],
			Group:     h[headerGroup],
			Attempts:  h[headerAttempts],
			Replays:   replays(m),
		})
		return nil
	})
	return out, err
}

// Replay возвращает события в исходный топик. То, что возвращали уже maxReplays раз,
// без force перекладывает в конец DLQ: событие остаётся в списке, но по кругу не ходит.
func (d *DLQ) Replay(ctx context.Context, force bool) (ReplayResult, error) {
	var res ReplayResult
	w := newWriter(d.brokers)
	defer w.Close()

	err := d.each(ctx, func(m kafka.Message) error {
		n := replays(m)
		out := kafka.Message{Key: m.Key, Value: m.Value}
		skip := n >= maxReplays && !force
		if skip {
			out.Topic, out.Headers = d.topic, m.Headers
		} else {
			out.Topic = d.source
			out.Headers = append(withoutNote(m.Headers), header(headerReplays, strconv.Itoa(n+1)))
		}

		// Сначала отправка, потом commit: при сбое между ними будет дубль, но не потеря.
		if err := w.WriteMessages(ctx, out); err != nil {
			return err
		}

		if err := d.commit(ctx, m); err != nil {
			return err
		}

		if skip {
			res.Skipped++
			slog.Warn("replay limit reached, event stays in dlq", append(position(m), "replays", n)...)
			return nil
		}

		res.Sent++
		return nil
	})
	return res, err
}

// each обходит ожидающие события. Конец топика запоминает в начале: если событие
// тут же вернётся в DLQ, в этот раз мы его не увидим и не зациклимся.
func (d *DLQ) each(ctx context.Context, fn func(kafka.Message) error) error {
	offsets, err := groupOffsets(ctx, d.client, d.topic, replayGroup)
	if err != nil {
		return err
	}

	for _, p := range offsets {
		if p.next >= p.end {
			continue
		}

		if err := d.eachInPartition(ctx, p, fn); err != nil {
			return err
		}
	}

	return nil
}

func (d *DLQ) eachInPartition(ctx context.Context, p partitionOffsets, fn func(kafka.Message) error) error {
	r := kafka.NewReader(kafka.ReaderConfig{Brokers: d.brokers, Topic: d.topic, Partition: p.partition, MaxWait: maxWait})
	defer r.Close()
	if err := r.SetOffset(p.next); err != nil {
		return err
	}

	for next := p.next; next < p.end; {
		m, err := r.ReadMessage(ctx)
		if err != nil {
			return err
		}

		if m.Offset >= p.end {
			return nil
		}

		if err := fn(m); err != nil {
			return err
		}

		next = m.Offset + 1
	}

	return nil
}

func (d *DLQ) commit(ctx context.Context, m kafka.Message) error {
	// Событие уже отправлено: сдаться здесь значит отправить его второй раз при следующем запуске.
	return waitCoordinator(ctx, func() error {
		res, err := d.client.OffsetCommit(ctx, &kafka.OffsetCommitRequest{
			GroupID:      replayGroup,
			GenerationID: -1, // без участия в группе: команду запускают вручную и ненадолго
			Topics:       map[string][]kafka.OffsetCommit{d.topic: {{Partition: m.Partition, Offset: m.Offset + 1}}},
		})
		if err != nil {
			return err
		}

		for _, p := range res.Topics[d.topic] {
			if p.Error != nil {
				return p.Error
			}
		}

		return nil
	})
}

func replays(m kafka.Message) int {
	n, _ := strconv.Atoi(toMessage(m).Headers[headerReplays]) // нет заголовка: ещё не возвращали
	return n
}
