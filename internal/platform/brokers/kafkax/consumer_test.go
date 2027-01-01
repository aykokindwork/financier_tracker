package kafkax

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	promtest "github.com/prometheus/client_golang/prometheus/testutil"
	"github.com/segmentio/kafka-go"
	"github.com/stretchr/testify/require"

	"github.com/aykokindwork/financier_tracker/internal/platform/app/apperr"
	"github.com/aykokindwork/financier_tracker/internal/platform/observability/metrics"
)

// fakeReader отдаёт сообщения по порядку, а потом ждёт остановки, как настоящий.
type fakeReader struct {
	msgs      []kafka.Message
	fetchErrs int // столько первых чтений падает
	committed []int64
}

func (f *fakeReader) FetchMessage(ctx context.Context) (kafka.Message, error) {
	if f.fetchErrs > 0 {
		f.fetchErrs--
		return kafka.Message{}, errors.New("no brokers")
	}

	if len(f.msgs) == 0 {
		<-ctx.Done()
		return kafka.Message{}, ctx.Err()
	}

	m := f.msgs[0]
	f.msgs = f.msgs[1:]
	return m, nil
}

func (f *fakeReader) CommitMessages(ctx context.Context, msgs ...kafka.Message) error {
	for _, m := range msgs {
		f.committed = append(f.committed, m.Offset)
	}

	return ctx.Err()
}

func (f *fakeReader) Close() error { return nil }

// fakeDLQ запоминает записанное.
type fakeDLQ struct {
	errs int // столько первых записей падает
	msgs []kafka.Message
	at   []time.Duration
}

func (f *fakeDLQ) Check(context.Context) error { return nil }

func (f *fakeDLQ) Write(_ context.Context, m kafka.Message) error {
	if f.errs > 0 {
		f.errs--
		return errors.New("no topic")
	}

	f.msgs = append(f.msgs, m)
	f.at = append(f.at, sinceStart())
	return nil
}

func (f *fakeDLQ) Close() error { return nil }

// run прогоняет сообщения через consumer. Время внутри ненастоящее, limit это сколько его пройдёт до остановки.
func run(t *testing.T, r *fakeReader, limit time.Duration, handle Handler) *fakeDLQ {
	t.Helper()
	dlq := &fakeDLQ{}
	runWith(t, r, dlq, limit, handle)
	return dlq
}

func runWith(t *testing.T, r *fakeReader, dlq *fakeDLQ, limit time.Duration, handle Handler) {
	t.Helper()
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithTimeout(t.Context(), limit)
		defer cancel()
		newConsumer(r, dlq, t.Name(), "g").Run(ctx, handle)
		require.Equal(t, limit, sinceStart()) // остановка не ждёт конца паузы
	})
}

// В synctest часы всегда стартуют с этого момента.
func sinceStart() time.Duration {
	return time.Since(time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC))
}

func messages(values ...string) *fakeReader {
	r := &fakeReader{}
	for i, v := range values {
		r.msgs = append(r.msgs, kafka.Message{Topic: "t", Offset: int64(i), Value: []byte(v)})
	}

	return r
}

func captureLog(t *testing.T) *bytes.Buffer {
	t.Helper()
	var out bytes.Buffer
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&out, nil)))
	t.Cleanup(func() { slog.SetDefault(old) })
	return &out
}

func TestClassify(t *testing.T) {
	for _, tt := range []struct {
		err  error
		want failure
	}{
		{apperr.ErrStorageUnavailable, temporary},
		{fmt.Errorf("%w: %w", apperr.ErrStorageUnavailable, errors.New("dial")), temporary},
		{apperr.ErrEventInvalid, permanent},
		{apperr.ErrEventUnknownType, permanent},
		{apperr.ErrAccountNotFound, permanent},
		{apperr.ErrAlreadyExists, permanent},
		{errors.New("boom"), unknown},
		{context.DeadlineExceeded, unknown}, // repository должен был перевести
		{apperr.New(apperr.KindInternal, "x", "x"), unknown},
		{apperr.ErrUnauthorized, unknown},
	} {
		require.Equal(t, tt.want, classify(tt.err), "%v", tt.err)
	}
}

func TestRun_TemporaryIsNeverDropped(t *testing.T) {
	log := captureLog(t)
	calls := map[string]int{}
	r := messages("a", "b")
	dlq := run(t, r, 3*time.Hour, func(_ context.Context, m Message) error {
		calls[string(m.Value)]++
		if sinceStart() < 2*time.Hour { // база лежит два часа
			return apperr.ErrStorageUnavailable
		}

		return nil
	})
	require.Greater(t, calls["a"], 100)
	require.Equal(t, 1, calls["b"])
	require.Equal(t, []int64{0, 1}, r.committed)
	require.Empty(t, dlq.msgs)
	require.Contains(t, log.String(), "handled after retries")

	// 9 записей, пока паузы растут, дальше не чаще раза в минуту.
	lines := strings.Count(log.String(), "kafka event retry")
	require.LessOrEqual(t, lines, 9+120)
	require.Greater(t, lines, 60)
}

func TestRun_PermanentIsTriedOnce(t *testing.T) {
	log := captureLog(t)
	r := messages("secret-body", "good")
	var calls []string
	dlq := run(t, r, time.Second, func(_ context.Context, m Message) error {
		calls = append(calls, string(m.Value))
		if string(m.Value) == "good" {
			return nil
		}

		return apperr.ErrEventInvalid
	})
	require.Equal(t, []string{"secret-body", "good"}, calls)
	require.Equal(t, []int64{0, 1}, r.committed)
	require.Len(t, dlq.msgs, 1)
	require.Equal(t, "secret-body", string(dlq.msgs[0].Value))
	require.Equal(t, 1.0, promtest.ToFloat64(metrics.ConsumerMessages.WithLabelValues(t.Name(), "g", "ok")))
	require.Equal(t, 1.0, promtest.ToFloat64(metrics.ConsumerMessages.WithLabelValues(t.Name(), "g", "dlq")))
	require.Contains(t, log.String(), "offset=0 attempts=1 kind=permanent")
	require.NotContains(t, log.String(), "secret-body")
}

func TestRun_UnknownHasLimit(t *testing.T) {
	captureLog(t)
	r := messages("bad", "bad", "good")
	var at []time.Duration
	dlq := run(t, r, 10*time.Minute, func(_ context.Context, m Message) error {
		if string(m.Value) == "good" {
			return nil
		}

		at = append(at, sinceStart())
		return errors.New("boom")
	})
	require.Len(t, dlq.msgs, 2)
	require.Equal(t, 2.0*(maxUnknown-1), promtest.ToFloat64(metrics.ConsumerRetries.WithLabelValues(t.Name(), "g", "unknown")))
	require.Len(t, at, 2*maxUnknown) // у второго события свой счётчик
	require.Equal(t, []int64{0, 1, 2}, r.committed)
	spent := at[maxUnknown-1] - at[0]
	require.GreaterOrEqual(t, spent, 40*time.Second)
	require.LessOrEqual(t, spent, 81*time.Second)
}

// Долгий простой базы не должен съесть попытки, отведённые непонятной ошибке.
func TestRun_TemporaryDoesNotSpendUnknownAttempts(t *testing.T) {
	captureLog(t)
	r := messages("a")
	calls := 0
	run(t, r, time.Hour, func(context.Context, Message) error {
		calls++
		switch {
		case calls <= 20:
			return apperr.ErrStorageUnavailable
		case calls < 20+maxUnknown:
			return errors.New("boom")
		default:
			return nil
		}
	})
	require.Equal(t, 20+maxUnknown, calls)
	require.Equal(t, []int64{0}, r.committed)
}

func TestRun_StopDuringPauseDoesNotCommit(t *testing.T) {
	captureLog(t)
	for _, err := range []error{apperr.ErrStorageUnavailable, errors.New("boom")} {
		r := messages("a", "b")
		dlq := run(t, r, 20*time.Second, func(context.Context, Message) error { return err })
		require.Empty(t, r.committed)
		require.Empty(t, dlq.msgs)
	}
}

// Остановка застала сам обработчик: какую бы ошибку он ни вернул, событие не теряем.
func TestRun_StopDuringHandleDoesNotCommit(t *testing.T) {
	captureLog(t)
	r := messages("a")
	dlq := run(t, r, time.Second, func(ctx context.Context, _ Message) error {
		<-ctx.Done()
		return apperr.ErrEventInvalid
	})
	require.Empty(t, r.committed)
	require.Empty(t, dlq.msgs)
}

func TestRun_FetchErrorsDoNotStop(t *testing.T) {
	captureLog(t)
	r := messages("a")
	r.fetchErrs = 5
	run(t, r, time.Minute, func(context.Context, Message) error { return nil })
	require.Equal(t, []int64{0}, r.committed)
}

// DLQ недоступна: стоим и повторяем, событие не подтверждаем, пока не запишем.
func TestRun_DLQDown(t *testing.T) {
	captureLog(t)
	bad := func(context.Context, Message) error { return apperr.ErrEventInvalid }

	r, dlq := messages("a"), &fakeDLQ{errs: 5}
	runWith(t, r, dlq, time.Minute, bad)
	require.Len(t, dlq.msgs, 1)
	require.GreaterOrEqual(t, dlq.at[0], 3*time.Second) // пять пауз: 0,2 + 0,4 + 0,8 + 1,6 + 3,2, минус jitter
	require.Equal(t, []int64{0}, r.committed)

	r, dlq = messages("a"), &fakeDLQ{errs: 1000}
	runWith(t, r, dlq, time.Minute, bad)
	require.Empty(t, dlq.msgs)
	require.Empty(t, r.committed)
}

func TestRun_StuckMetric(t *testing.T) {
	captureLog(t)
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		release := make(chan struct{})
		done := make(chan struct{})
		go func() {
			defer close(done)
			newConsumer(messages("a"), &fakeDLQ{}, "stuck", "g").Run(ctx, func(context.Context, Message) error {
				<-release // обработчик завис
				return nil
			})
		}()

		time.Sleep(5 * time.Minute)
		require.Equal(t, 300.0, metrics.ConsumerStuck.Seconds("stuck", "g"))
		close(release)
		synctest.Wait()
		require.Zero(t, metrics.ConsumerStuck.Seconds("stuck", "g"))
		cancel()
		<-done
	})
}

func TestDeadLetter(t *testing.T) {
	in := kafka.Message{
		Topic: "events", Partition: 1, Offset: 4521, Key: []byte("7"), Value: []byte("{broken"),
		Headers: []kafka.Header{
			header("event_id", "5"), header("dup", "1"), header("dup", "2"),
			header("traceparent", "00-aa-bb-01"),
			header("dlq_error_code", "old"), header("dlq_replays", "2"), // событие уже возвращали
		},
	}
	cause := fmt.Errorf("%w: amount 4590 is out of range", apperr.ErrStorageRejected)
	out := deadLetter(in, "aggregates", cause, 3, time.Date(2026, 12, 31, 10, 0, 0, 0, time.UTC))

	require.Equal(t, in.Key, out.Key)
	require.Equal(t, in.Value, out.Value)
	require.Equal(t, []kafka.Header{
		header("event_id", "5"), header("dup", "1"), header("dup", "2"),
		header("traceparent", "00-aa-bb-01"),
		header("dlq_replays", "2"),
		header("dlq_topic", "events"), header("dlq_partition", "1"), header("dlq_offset", "4521"),
		header("dlq_group", "aggregates"), header("dlq_error_code", "storage_rejected"),
		header("dlq_attempts", "3"), header("dlq_failed_at", "2026-12-31T10:00:00Z"),
	}, out.Headers)
	require.Equal(t, "internal", errorCode(errors.New("password=123"))) // чужой текст не показываем
}

func TestNewDLQ_Topic(t *testing.T) {
	for _, topic := range []string{"", "transactions.events", ".dlq"} {
		_, err := NewDLQ(nil, topic)
		require.ErrorIs(t, err, apperr.ErrDLQTopic, topic)
	}
}
