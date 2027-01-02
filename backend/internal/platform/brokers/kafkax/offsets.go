package kafkax

import (
	"context"
	"fmt"
	"log/slog"
	"strconv"
	"time"

	"github.com/segmentio/kafka-go"

	"github.com/aykokindwork/financier_tracker/internal/platform/observability/metrics"
)

// partitionOffsets это границы партиции и место, с которого группа продолжит чтение.
type partitionOffsets struct {
	partition int
	next      int64
	end       int64 // offset, который получит следующее новое сообщение
}

func newClient(brokers []string) *kafka.Client {
	return &kafka.Client{Addr: kafka.TCP(brokers...), Timeout: 5 * time.Second}
}

func partitionsOf(ctx context.Context, cl *kafka.Client, topic string) ([]int, error) {
	meta, err := cl.Metadata(ctx, &kafka.MetadataRequest{Topics: []string{topic}})
	if err != nil {
		return nil, err
	}

	var ids []int
	for _, t := range meta.Topics {
		if t.Error != nil {
			return nil, fmt.Errorf("topic %s: %w", topic, t.Error)
		}

		for _, p := range t.Partitions {
			ids = append(ids, p.ID)
		}
	}

	return ids, nil
}

// groupOffsets спрашивает позиции у самой Kafka. Reader для этого не годится: пока
// обработчик занят одним сообщением, он не знает о новых и показывает старое число.
func groupOffsets(ctx context.Context, cl *kafka.Client, topic, group string) ([]partitionOffsets, error) {
	ids, err := partitionsOf(ctx, cl, topic)
	if err != nil {
		return nil, err
	}

	// Сначала подтверждённое, потом границы: иначе между запросами next мог бы обогнать end.
	committed := map[int]int64{}
	err = waitCoordinator(ctx, func() error {
		fetched, err := cl.OffsetFetch(ctx, &kafka.OffsetFetchRequest{
			GroupID: group, Topics: map[string][]int{topic: ids},
		})
		if err == nil {
			err = fetched.Error
		}

		if err != nil {
			return err
		}

		for _, p := range fetched.Topics[topic] {
			if p.Error != nil {
				return p.Error
			}

			committed[p.Partition] = p.CommittedOffset
		}

		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("offsets of group %s: %w", group, err)
	}

	var reqs []kafka.OffsetRequest
	for _, id := range ids {
		reqs = append(reqs, kafka.FirstOffsetOf(id), kafka.LastOffsetOf(id))
	}

	bounds, err := cl.ListOffsets(ctx, &kafka.ListOffsetsRequest{Topics: map[string][]kafka.OffsetRequest{topic: reqs}})
	if err != nil {
		return nil, fmt.Errorf("bounds of topic %s: %w", topic, err)
	}

	var out []partitionOffsets
	for _, p := range bounds.Topics[topic] {
		if p.Error != nil {
			return nil, fmt.Errorf("bounds of topic %s: %w", topic, p.Error)
		}

		out = append(out, partitionOffsets{
			partition: p.Partition,
			// Группа ещё ничего не подтвердила (-1) или старое уже удалено: читать с начала.
			next: max(committed[p.Partition], p.FirstOffset),
			end:  p.LastOffset,
		})
	}

	return out, nil
}

// WatchLag обновляет метрику отставания, пока не отменят ctx. От обработчика не зависит.
func WatchLag(ctx context.Context, brokers []string, topic, group string) {
	cl := newClient(brokers)
	metrics.Poll(ctx, func(pctx context.Context) {
		offsets, err := groupOffsets(pctx, cl, topic, group)
		if err != nil {
			if ctx.Err() == nil {
				slog.Warn("kafka lag", "topic", topic, "group", group, "err", err)
			}

			// Лучше никакого числа, чем старое: оно выглядело бы как «всё хорошо».
			metrics.ConsumerLag.DeletePartialMatch(map[string]string{"topic": topic, "group": group})
			return
		}

		for _, p := range offsets {
			metrics.ConsumerLag.WithLabelValues(topic, group, strconv.Itoa(p.partition)).Set(float64(p.end - p.next))
		}
	})
}
