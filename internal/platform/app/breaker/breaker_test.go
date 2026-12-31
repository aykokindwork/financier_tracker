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

// Параллельные запросы: часть началась до открытия и закончилась после.
func TestBreakerIgnoresLateResults(t *testing.T) {
	now := time.Unix(0, 0)
	b := NewBreaker(2, 10*time.Second)
	b.now = func() time.Time { return now }
	b.Failure()
	b.Failure()
	require.True(t, b.IsOpen())

	now = now.Add(9 * time.Second)
	b.Failure() // не продлевает паузу
	b.Success() // и не закрывает раньше времени
	require.False(t, b.Allow())

	now = now.Add(time.Second)
	require.True(t, b.Allow())
	b.Failure() // а вот неудача пробного запроса начинает паузу заново
	now = now.Add(9 * time.Second)
	require.False(t, b.Allow())
}
