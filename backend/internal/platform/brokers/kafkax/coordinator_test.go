package kafkax

import (
	"context"
	"fmt"
	"testing"
	"testing/synctest"
	"time"

	"github.com/segmentio/kafka-go"
	"github.com/stretchr/testify/require"
)

func TestWaitCoordinator(t *testing.T) {
	for name, tt := range map[string]struct {
		errs  []error // ответы по порядку, последний повторяется
		calls int
	}{
		"ready":            {[]error{nil}, 1},
		"ready later":      {[]error{kafka.NotCoordinatorForGroup, fmt.Errorf("fetch: %w", kafka.GroupCoordinatorNotAvailable), kafka.GroupLoadInProgress, nil}, 4},
		"another error":    {[]error{kafka.GroupAuthorizationFailed}, 1},
		"never gets ready": {[]error{kafka.NotCoordinatorForGroup}, coordinatorAttempts},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				calls := 0
				err := waitCoordinator(t.Context(), func() error {
					calls++
					return tt.errs[min(calls, len(tt.errs))-1]
				})
				require.Equal(t, tt.errs[len(tt.errs)-1], err)
				require.Equal(t, tt.calls, calls)
			})
		})
	}

	synctest.Test(t, func(t *testing.T) { // отмена не ждёт все попытки
		ctx, cancel := context.WithTimeout(t.Context(), time.Second)
		defer cancel()
		start := time.Now()
		err := waitCoordinator(ctx, func() error { return kafka.NotCoordinatorForGroup })
		require.ErrorIs(t, err, kafka.NotCoordinatorForGroup)
		require.Equal(t, time.Second, time.Since(start))
	})
}
