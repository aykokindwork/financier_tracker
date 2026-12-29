//go:build integration

package integration_test

import (
	"context"
	"fmt"
	"net/http"
	"sync"
	"testing"
	"time"

	"github.com/aykokindwork/financier_tracker/internal/platform/brokers/kafkax"
	"github.com/aykokindwork/financier_tracker/internal/platform/storage/mongox"
	"github.com/aykokindwork/financier_tracker/internal/platform/web/audit"
	"github.com/aykokindwork/financier_tracker/internal/platform/web/httpx"
	"github.com/aykokindwork/financier_tracker/internal/repository"
	"github.com/aykokindwork/financier_tracker/internal/service"
	"github.com/segmentio/kafka-go"
	"github.com/stretchr/testify/require"
	"go.mongodb.org/mongo-driver/v2/bson"
)

const kafkaAddr = "localhost:9092"

func newTopic(t *testing.T) string {
	t.Helper()
	conn, err := kafka.Dial("tcp", kafkaAddr)
	require.NoError(t, err, "нужен make up")
	topic := fmt.Sprintf("test-%d", time.Now().UnixNano())
	require.NoError(t, conn.CreateTopics(kafka.TopicConfig{
		Topic:             topic,
		NumPartitions:     1,
		ReplicationFactor: 1,
	}))
	t.Cleanup(func() {
		_ = conn.DeleteTopics(topic)
		_ = conn.Close()
	})
	require.Eventually(t, func() bool {
		p, err := conn.ReadPartitions(topic)
		if err != nil || len(p) != 1 {
			return false
		}

		l, err := kafka.DialLeader(context.Background(), "tcp", kafkaAddr, topic, 0)
		if err != nil {
			return false
		}

		_ = l.Close()
		return true
	}, 10*time.Second, 100*time.Millisecond)
	return topic
}

func TestPipelineDB_KafkaToTotals(t *testing.T) {
	e := newEnv(t)
	u := e.newUser(t, "a@b.com")
	topic := newTopic(t)

	producer := kafkax.NewProducer([]string{kafkaAddr}, topic)
	consumer := kafkax.NewConsumer([]string{kafkaAddr}, topic, topic)
	relay := service.NewRelay(repository.NewOutboxRepository(e.db), producer)
	agg := service.NewAggregator(repository.NewAggregateRepository(e.db))

	ctx, cancel := context.WithCancel(context.Background())
	var wg sync.WaitGroup
	wg.Go(func() { relay.Run(ctx) })
	wg.Go(func() { consumer.Run(ctx, agg.Handle) })
	defer func() {
		cancel()
		wg.Wait()
		_ = consumer.Close()
		_ = producer.Close()
	}()

	for i, amount := range []int64{100, 250} {
		r := e.call(t, "POST", "/transactions", u.token, idem(fmt.Sprint(i)), txBody(u, amount))
		require.Equal(t, http.StatusCreated, r.status, string(r.body))
	}

	require.Eventually(t, func() bool {
		var got struct{ Total, Count int64 }
		err := e.db.Raw(`SELECT COALESCE(SUM(total), 0)::bigint AS total,
			COALESCE(SUM(count), 0)::bigint AS count FROM monthly_totals`).Scan(&got).Error
		return err == nil && got.Total == 350 && got.Count == 2
	}, 30*time.Second, 200*time.Millisecond)
}

func TestPipelineDB_AuditToMongo(t *testing.T) {
	topic := newTopic(t)
	producer := kafkax.NewProducer([]string{kafkaAddr}, topic)
	consumer := kafkax.NewConsumer([]string{kafkaAddr}, topic, topic)
	sink := audit.NewAsyncSink(producer, 10)
	e := newEnv(t, httpx.Audit(sink))

	require.Eventually(t, func() bool {
		return producer.Publish(context.Background(), []kafkax.Message{{Key: []byte("warmup"), Value: []byte("{}")}}) == nil
	}, 10*time.Second, 100*time.Millisecond)

	client, err := mongox.Open("mongodb://localhost:27017")
	require.NoError(t, err)
	coll := client.Database("finance_test").Collection(topic)
	store := service.NewAuditStore(repository.NewAuditRepository(coll))

	ctx, cancel := context.WithCancel(context.Background())
	var wg sync.WaitGroup
	wg.Go(func() { sink.Run(ctx) })
	wg.Go(func() { consumer.Run(ctx, store.Handle) })
	defer func() {
		cancel()
		wg.Wait()
		_ = consumer.Close()
		_ = producer.Close()
		_ = coll.Drop(context.Background())
		_ = client.Disconnect(context.Background())
	}()

	r := e.call(t, "POST", "/auth/register", "", nil,
		map[string]any{
			"email":    "audit@b.com",
			"password": "very-secret-123",
		})
	require.Equal(t, http.StatusCreated, r.status, string(r.body))
	id := r.header.Get("X-Request-ID")
	require.NotEmpty(t, id)

	var rec audit.Record
	require.Eventually(t, func() bool {
		return coll.FindOne(ctx, bson.M{"_id": id}).Decode(&rec) == nil
	}, 30*time.Second, 200*time.Millisecond)

	require.Equal(t, http.StatusCreated, rec.Status)
	require.Contains(t, rec.Body, "MASKED")
	require.NotContains(t, fmt.Sprintf("%+v", rec), "very-secret-123")
}
