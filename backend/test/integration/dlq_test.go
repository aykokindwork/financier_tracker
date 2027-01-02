//go:build integration

package integration_test

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	promtest "github.com/prometheus/client_golang/prometheus/testutil"
	"github.com/segmentio/kafka-go"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	outboxrepository "github.com/aykokindwork/financier_tracker/internal/features/outbox/repository"
	outboxservice "github.com/aykokindwork/financier_tracker/internal/features/outbox/service"
	reportrepository "github.com/aykokindwork/financier_tracker/internal/features/report/repository"
	reportservice "github.com/aykokindwork/financier_tracker/internal/features/report/service"
	"github.com/aykokindwork/financier_tracker/internal/platform/app/apperr"
	"github.com/aykokindwork/financier_tracker/internal/platform/brokers/kafkax"
	"github.com/aykokindwork/financier_tracker/internal/platform/observability/metrics"
)

func openDLQ(t *testing.T, topic string) *kafkax.DLQ {
	t.Helper()
	dlq, err := kafkax.NewDLQ([]string{kafkaAddr}, topic+".dlq")
	require.NoError(t, err)
	return dlq
}

func listDLQ(t *testing.T, topic string) []kafkax.DeadLetter {
	t.Helper()
	letters, err := openDLQ(t, topic).List(context.Background())
	require.NoError(t, err)
	return letters
}

// waitDLQ ждёт, пока список событий в DLQ не станет таким, как нужно. Ошибка значит «ещё рано»:
// клиент Kafka не сразу узнаёт о топике, который тест только что создал.
func waitDLQ(t *testing.T, topic string, ready func([]kafkax.DeadLetter) bool) {
	t.Helper()
	dlq := openDLQ(t, topic)
	require.EventuallyWithT(t, func(c *assert.CollectT) {
		letters, err := dlq.List(context.Background())
		require.NoError(c, err)
		require.True(c, ready(letters), "%+v", letters)
	}, 30*time.Second, 200*time.Millisecond)
}

func hasLetters(n int) func([]kafkax.DeadLetter) bool {
	return func(l []kafkax.DeadLetter) bool { return len(l) == n }
}

func replay(t *testing.T, topic string, force bool) kafkax.ReplayResult {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	res, err := openDLQ(t, topic).Replay(ctx, force)
	require.NoError(t, err)
	return res
}

// startConsumer запускает consumer. Возвращённая функция останавливает его и ждёт завершения.
func startConsumer(t *testing.T, topic string, handle kafkax.Handler) func() {
	t.Helper()
	c := kafkax.NewConsumer([]string{kafkaAddr}, topic, topic)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		c.Run(ctx, handle)
	}()
	stop := sync.OnceFunc(func() {
		cancel()
		<-done
		_ = c.Close()
	})
	t.Cleanup(stop)
	return stop
}

func publish(t *testing.T, topic string, msgs ...kafkax.Message) {
	t.Helper()
	p := kafkax.NewProducer([]string{kafkaAddr}, topic)
	defer p.Close()
	require.Eventually(t, func() bool { // клиент не сразу узнаёт о новом топике
		return p.Publish(context.Background(), msgs) == nil
	}, 15*time.Second, 200*time.Millisecond)
}

// Главный сценарий: событие не поняли, код починили, событие вернули, отчёт верный.
func TestDLQDB_ReplayFixesTotals(t *testing.T) {
	e := newEnv(t)
	u := e.newUser(t, "a@b.com")
	topic := newTopic(t)
	producer := kafkax.NewProducer([]string{kafkaAddr}, topic)
	defer producer.Close()
	outbox := outboxrepository.NewOutboxRepository(e.db)
	for i, amount := range []int64{100, 250} {
		r := e.call(t, "POST", "/transactions", u.token, idem(fmt.Sprint(i)), txBody(u, amount))
		require.Equal(t, http.StatusCreated, r.status, string(r.body))
	}

	backlog, err := outbox.Backlog(context.Background())
	require.NoError(t, err)
	require.EqualValues(t, 2, backlog.Count)
	require.Greater(t, backlog.OldestSeconds, 0.0)

	ctx, cancel := context.WithCancel(context.Background())
	var wg sync.WaitGroup
	wg.Go(func() { outboxservice.NewRelay(outbox, producer).Run(ctx) })
	defer func() {
		cancel()
		wg.Wait()
	}()

	var fixed atomic.Bool
	agg := reportservice.NewAggregator(reportrepository.NewAggregateRepository(e.db))
	startConsumer(t, topic, func(ctx context.Context, m kafkax.Message) error {
		if !fixed.Load() {
			return apperr.ErrEventUnknownType
		}

		return agg.Handle(ctx, m)
	})
	waitDLQ(t, topic, hasLetters(2))
	require.Zero(t, e.countProcessed(t))

	backlog, err = outbox.Backlog(context.Background())
	require.NoError(t, err)
	require.Zero(t, backlog.Count)
	require.Zero(t, backlog.OldestSeconds)

	fixed.Store(true)
	require.Equal(t, kafkax.ReplayResult{Sent: 2}, replay(t, topic, false))
	require.Eventually(t, func() bool { return e.countProcessed(t) == 2 }, 20*time.Second, 100*time.Millisecond)
	require.Empty(t, listDLQ(t, topic))
	require.Zero(t, replay(t, topic, false)) // второй раз возвращать нечего

	query, err := os.ReadFile("../../scripts/reconcile.sql")
	require.NoError(t, err)
	var diff []map[string]any
	require.NoError(t, e.db.Raw(string(query)).Scan(&diff).Error)
	require.Empty(t, diff)
}

// Причину не устранили: команда завершается, а не гоняет событие по кругу.
func TestDLQ_ReplayLimit(t *testing.T) {
	t.Parallel()
	topic := newTopic(t)
	var calls atomic.Int32
	startConsumer(t, topic, func(context.Context, kafkax.Message) error {
		calls.Add(1)
		return apperr.ErrEventInvalid
	})
	publish(t, topic, kafkax.Message{Key: []byte("1"), Value: []byte("{broken")})

	waitReplays := func(n int) {
		t.Helper()
		waitDLQ(t, topic, func(l []kafkax.DeadLetter) bool { return len(l) == 1 && l[0].Replays == n })
	}
	waitReplays(0)
	for i := 1; i <= 3; i++ {
		require.Equal(t, kafkax.ReplayResult{Sent: 1}, replay(t, topic, false))
		waitReplays(i)
	}

	for range 2 { // лимит: событие не отправляем, но и не теряем
		require.Equal(t, kafkax.ReplayResult{Skipped: 1}, replay(t, topic, false))
		waitReplays(3)
	}

	require.EqualValues(t, 4, calls.Load())
	require.Equal(t, kafkax.ReplayResult{Sent: 1}, replay(t, topic, true))
	waitReplays(4)
}

// Ключ, тело и заголовки проходят DLQ и возврат байт в байт.
func TestDLQ_MessageIsUnchanged(t *testing.T) {
	t.Parallel()
	topic := newTopic(t)
	in := kafka.Message{
		Key: []byte("7\x00\xff"), Value: []byte("{broken \xff\x00"),
		Headers: []kafka.Header{{Key: "event_id", Value: []byte("5")}, {Key: "dup", Value: []byte("1")}, {Key: "dup", Value: []byte{0, 255}}},
	}
	w := &kafka.Writer{Addr: kafka.TCP(kafkaAddr), Topic: topic, BatchTimeout: 10 * time.Millisecond}
	require.Eventually(t, func() bool { // клиент не сразу узнаёт о новом топике
		return w.WriteMessages(context.Background(), in) == nil
	}, 15*time.Second, 200*time.Millisecond)
	require.NoError(t, w.Close())

	stop := startConsumer(t, topic, func(context.Context, kafkax.Message) error { return apperr.ErrEventInvalid })
	waitDLQ(t, topic, hasLetters(1))
	stop()

	dead := readAt(t, topic+".dlq", 0)
	require.Equal(t, in.Key, dead.Key)
	require.Equal(t, in.Value, dead.Value)
	require.Equal(t, in.Headers, dead.Headers[:3])
	require.Len(t, dead.Headers, 3+7)

	replay(t, topic, false)
	back := readAt(t, topic, 1)
	require.Equal(t, in.Key, back.Key)
	require.Equal(t, in.Value, back.Value)
	require.Equal(t, append(in.Headers, kafka.Header{Key: "dlq_replays", Value: []byte("1")}), back.Headers)
}

func readAt(t *testing.T, topic string, offset int64) kafka.Message {
	t.Helper()
	r := kafka.NewReader(kafka.ReaderConfig{Brokers: []string{kafkaAddr}, Topic: topic, MaxWait: time.Second})
	defer r.Close()
	require.NoError(t, r.SetOffset(offset))
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	m, err := r.ReadMessage(ctx)
	require.NoError(t, err)
	return m
}

// Топика DLQ нет: событие ждёт. Перезапуск его не теряет, после создания топика оно в DLQ.
func TestDLQ_TopicCreatedLater(t *testing.T) {
	t.Parallel()
	topic := fmt.Sprintf("test-late-%d", time.Now().UnixNano())
	createTopic(t, topic)
	publish(t, topic, kafkax.Message{Value: []byte("bad")}, kafkax.Message{Value: []byte("good")})

	var bad, good atomic.Int32
	handle := func(_ context.Context, m kafkax.Message) error {
		if string(m.Value) == "bad" {
			bad.Add(1)
			return apperr.ErrEventInvalid
		}

		good.Add(1)
		return nil
	}
	stop := startConsumer(t, topic, handle)
	require.Eventually(t, func() bool { return bad.Load() == 1 }, 30*time.Second, 50*time.Millisecond)
	time.Sleep(time.Second) // успеть несколько раз не записать
	stop()
	require.Zero(t, good.Load())

	startConsumer(t, topic, handle)
	require.Eventually(t, func() bool { return bad.Load() == 2 }, 30*time.Second, 50*time.Millisecond)
	createTopic(t, topic+".dlq")
	require.Eventually(t, func() bool { return good.Load() == 1 }, 30*time.Second, 100*time.Millisecond)
	waitDLQ(t, topic, hasLetters(1))
}

// Отставание верное, даже когда consumer застрял на первом событии.
func TestLag_StuckConsumer(t *testing.T) {
	t.Parallel()
	topic := newTopic(t)
	publish(t, topic, kafkax.Message{Value: []byte("first")})
	started, release := make(chan struct{}, 10), make(chan struct{})
	startConsumer(t, topic, func(context.Context, kafkax.Message) error {
		started <- struct{}{}
		<-release
		return nil
	})
	<-started
	publish(t, topic, make([]kafkax.Message, 4)...)

	lag := func() float64 {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel() // хватает на одно измерение
		kafkax.WatchLag(ctx, []string{kafkaAddr}, topic, topic)
		return promtest.ToFloat64(metrics.ConsumerLag.WithLabelValues(topic, topic, "0"))
	}
	require.Equal(t, 5.0, lag())
	close(release)
	require.Eventually(t, func() bool { return lag() == 0 }, 30*time.Second, 100*time.Millisecond)
}
