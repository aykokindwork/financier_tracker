package rates

import (
	"context"
	"errors"
	"math/big"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/require"

	ratemodel "github.com/aykokindwork/financier_tracker/internal/features/rate/model"
)

const ttl = 10 * time.Minute

// Часы synctest стартуют 01.01.2000, inBubble переводит их на 1 января 2020-го.
var (
	thisMonth = time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC)
	lastMonth = time.Date(2019, 12, 15, 0, 0, 0, 0, time.UTC)
	errDown   = errors.New("down")
)

// fakeSrc отдаёт таблицу, по курсу в которой видно, каким по счёту походом она получена.
type fakeSrc struct {
	calls      atomic.Int32
	delay      time.Duration
	down       bool
	incomplete bool
	mu         sync.Mutex
	from, to   time.Time
}

func (f *fakeSrc) Table(ctx context.Context, from, to time.Time) (ratemodel.RateTable, error) {
	n := f.calls.Add(1)
	f.mu.Lock()
	f.from, f.to = from, to
	f.mu.Unlock()
	select {
	case <-time.After(f.delay):
	case <-ctx.Done():
		return ratemodel.RateTable{}, ctx.Err()
	}

	if f.down {
		return ratemodel.RateTable{}, errDown
	}

	days := map[string]map[string]*big.Rat{"trip": {"N": big.NewRat(int64(n), 1)}}
	if !to.After(time.Now()) { // последний день периода уже наступил
		days[to.Format(ratemodel.DayLayout)] = days["trip"]
	}

	return ratemodel.RateTable{Base: "KZT", Complete: !f.incomplete, Days: days}, nil
}

func trip(t ratemodel.RateTable) string { return t.Days["trip"]["N"].RatString() }

func inBubble(t *testing.T, f func(t *testing.T, c *Cache, src *fakeSrc)) {
	t.Helper()
	synctest.Test(t, func(t *testing.T) {
		time.Sleep(time.Until(thisMonth))
		app, stop := context.WithCancel(context.Background())
		src := &fakeSrc{}
		f(t, NewCache(app, src, ttl), src)
		stop()
	})
}

func month(t *testing.T, c *Cache, day time.Time) ratemodel.RateTable {
	t.Helper()
	table, err := c.Month(t.Context(), day)
	require.NoError(t, err)
	return table
}

func TestCache_CurrentMonth(t *testing.T) {
	inBubble(t, func(t *testing.T, c *Cache, src *fakeSrc) {
		require.Equal(t, "1", trip(month(t, c, thisMonth)))
		require.Equal(t, time.Date(2019, 12, 25, 0, 0, 0, 0, time.UTC), src.from) // и неделя до месяца
		require.Equal(t, time.Date(2020, 1, 31, 0, 0, 0, 0, time.UTC), src.to)

		time.Sleep(ttl * 89 / 100) // jitter сокращает срок не больше чем на 10%
		require.Equal(t, "1", trip(month(t, c, thisMonth.AddDate(0, 0, 20))))
		time.Sleep(ttl * 12 / 100)
		require.Equal(t, "2", trip(month(t, c, thisMonth)))
	})
}

func TestCache_PastMonthIsForever(t *testing.T) {
	inBubble(t, func(t *testing.T, c *Cache, src *fakeSrc) {
		month(t, c, lastMonth)
		time.Sleep(365 * 24 * time.Hour)
		src.down = true
		table := month(t, c, lastMonth)
		require.Equal(t, "1", trip(table))
		require.False(t, table.Stale)
	})
}

// Месяц закончился, но таблицу загрузили ещё до конца: вечной её считать нельзя.
func TestCache_MonthEndsWhileCached(t *testing.T) {
	inBubble(t, func(t *testing.T, c *Cache, src *fakeSrc) {
		time.Sleep(30*24*time.Hour - time.Minute) // последняя минута 30 января
		month(t, c, thisMonth)
		time.Sleep(time.Hour)
		require.Equal(t, "2", trip(month(t, c, thisMonth)))
		time.Sleep(48 * time.Hour)
		require.Equal(t, "2", trip(month(t, c, thisMonth))) // 31-е уже внутри, дальше без срока
	})
}

// Дни ещё загружаются: дыра не должна остаться в кэше навсегда.
func TestCache_IncompletePastMonth(t *testing.T) {
	inBubble(t, func(t *testing.T, c *Cache, src *fakeSrc) {
		src.incomplete = true
		require.False(t, month(t, c, lastMonth).Complete)
		src.incomplete = false
		require.False(t, month(t, c, lastMonth).Complete)
		time.Sleep(incompleteTTL)
		require.True(t, month(t, c, lastMonth).Complete)
		time.Sleep(time.Hour)
		month(t, c, lastMonth)
		require.EqualValues(t, 2, src.calls.Load())
	})
}

func TestCache_ServiceDown(t *testing.T) {
	inBubble(t, func(t *testing.T, c *Cache, src *fakeSrc) {
		src.down = true
		_, err := c.Month(t.Context(), thisMonth)
		require.ErrorIs(t, err, errDown)

		src.down = false
		require.False(t, month(t, c, thisMonth).Stale)
		src.down = true
		time.Sleep(time.Hour)
		table := month(t, c, thisMonth)
		require.True(t, table.Stale)
		require.Equal(t, "2", trip(table))

		src.down = false // починили: признак stale в кэше не застрял
		require.False(t, month(t, c, thisMonth).Stale)

		src.down = true
		time.Sleep(staleFor)
		_, err = c.Month(t.Context(), thisMonth)
		require.ErrorIs(t, err, errDown)
	})
}

// Есть старая таблица, а сервис тормозит: ждём секунду, поход доходит до конца в фоне.
func TestCache_SlowServiceWithOldTable(t *testing.T) {
	inBubble(t, func(t *testing.T, c *Cache, src *fakeSrc) {
		month(t, c, thisMonth)
		time.Sleep(time.Hour)
		src.delay = 5 * time.Second
		start := time.Now()
		table := month(t, c, thisMonth)
		require.True(t, table.Stale)
		require.Equal(t, staleWait, time.Since(start))

		time.Sleep(5 * time.Second)
		table = month(t, c, thisMonth)
		require.False(t, table.Stale)
		require.Equal(t, "2", trip(table))
		require.EqualValues(t, 2, src.calls.Load())
	})
}

// 100 человек открыли отчёт, первый закрыл вкладку. Поход один, остальные получили ответ.
func TestCache_Singleflight(t *testing.T) {
	inBubble(t, func(t *testing.T, c *Cache, src *fakeSrc) {
		src.delay = time.Second
		var wg sync.WaitGroup
		var ok atomic.Int32
		first, cancel := context.WithCancel(t.Context())
		var firstErr error
		wg.Go(func() { _, firstErr = c.Month(first, thisMonth) })
		synctest.Wait()
		for range 99 {
			wg.Go(func() {
				if table, err := c.Month(t.Context(), thisMonth); err == nil && trip(table) == "1" {
					ok.Add(1)
				}
			})
		}

		time.Sleep(100 * time.Millisecond)
		start := time.Now()
		cancel()
		wg.Wait()
		require.ErrorIs(t, firstErr, context.Canceled)
		require.EqualValues(t, 99, ok.Load())
		require.EqualValues(t, 1, src.calls.Load())
		require.Equal(t, 900*time.Millisecond, time.Since(start))
	})
}

func TestCache_MonthsDoNotWaitForEachOther(t *testing.T) {
	inBubble(t, func(t *testing.T, c *Cache, src *fakeSrc) {
		src.delay = time.Second
		start := time.Now()
		var wg sync.WaitGroup
		for i := range 5 {
			wg.Go(func() { month(t, c, thisMonth.AddDate(0, -i, 0)) })
		}

		wg.Wait()
		require.Equal(t, time.Second, time.Since(start))
		require.EqualValues(t, 5, src.calls.Load())
	})
}

// Поход не может длиться вечно, и остановка приложения его прерывает.
func TestCache_TripIsLimited(t *testing.T) {
	inBubble(t, func(t *testing.T, c *Cache, src *fakeSrc) {
		src.delay = time.Hour
		start := time.Now()
		_, err := c.Month(t.Context(), thisMonth)
		require.ErrorIs(t, err, context.DeadlineExceeded)
		require.Equal(t, tripTimeout, time.Since(start))
	})

	synctest.Test(t, func(t *testing.T) {
		app, stop := context.WithTimeout(context.Background(), time.Second)
		defer stop()
		c := NewCache(app, &fakeSrc{delay: time.Hour}, ttl)
		start := time.Now()
		_, err := c.Month(context.Background(), thisMonth)
		require.Error(t, err)
		require.Equal(t, time.Second, time.Since(start))
	})
}

func TestCache_SizeIsLimited(t *testing.T) {
	inBubble(t, func(t *testing.T, c *Cache, src *fakeSrc) {
		for i := range maxMonths + 1 {
			month(t, c, lastMonth.AddDate(0, -i, 0))
			time.Sleep(time.Second)
			month(t, c, lastMonth) // этим месяцем пользуются постоянно
		}

		require.Len(t, c.months, maxMonths)
		require.EqualValues(t, maxMonths+1, src.calls.Load())
		month(t, c, lastMonth)
		require.EqualValues(t, maxMonths+1, src.calls.Load()) // нужный не вытеснили
		month(t, c, lastMonth.AddDate(0, -1, 0))
		require.EqualValues(t, maxMonths+2, src.calls.Load()) // а давно не нужный вытеснили
	})
}

func TestCache_BeforeFirstDay(t *testing.T) {
	inBubble(t, func(t *testing.T, c *Cache, src *fakeSrc) {
		require.Empty(t, month(t, c, firstDay.AddDate(0, 0, -1)).Days)
		require.Zero(t, src.calls.Load())
		month(t, c, firstDay)
		require.Equal(t, firstDay, src.from)
	})
}
