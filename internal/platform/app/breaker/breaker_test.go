package breaker

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestBreakerOpensAndRecovers(t *testing.T) {
	now := time.Unix(0, 0)
	b := NewBreaker(2, time.Minute)
	b.now = func() time.Time {
		return now
	}

	b.Failure()
	require.True(t, b.Allow())
	b.Failure()
	require.False(t, b.Allow()) // открыт

	now = now.Add(time.Minute)
	require.True(t, b.Allow())  // пробный
	require.False(t, b.Allow()) // второй ждёт
	b.Success()
	require.True(t, b.Allow())
}
