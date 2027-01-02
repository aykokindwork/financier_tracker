package audit

import (
	"context"
	"testing"

	"github.com/aykokindwork/financier_tracker/internal/platform/brokers/kafkax"
	"github.com/stretchr/testify/require"
)

type fakePub struct{ sent int }

func (f *fakePub) Publish(_ context.Context, m []kafkax.Message) error {
	f.sent += len(m)
	return nil
}

func TestAsyncSinkDropsWhenFullAndDrains(t *testing.T) {
	pub := &fakePub{}
	s := NewAsyncSink(pub, 2)
	for range 5 {
		s.Save(Record{RequestID: "x"}) // Run не запущен, очередь не разбирается
	}

	require.EqualValues(t, 3, s.dropped.Load())

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	s.Run(ctx)
	require.Equal(t, 2, pub.sent)
}
