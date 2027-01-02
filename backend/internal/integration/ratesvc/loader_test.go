package ratesvc

import (
	"context"
	"errors"
	"maps"
	"slices"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/aykokindwork/financier_tracker/internal/platform/app/apperr"
)

// В synctest часы стартуют 01.01.2000, поэтому «сегодня» в этих тестах именно этот день.
var day0 = date("2000-01-01")

func back(n int) time.Time { return day0.AddDate(0, 0, -n) }

type fakeSource struct {
	mu    sync.Mutex
	asked []time.Time
	at    []time.Time
	delay time.Duration
	err   func(day time.Time) error
}

func (f *fakeSource) Day(ctx context.Context, day time.Time) (DayRates, error) {
	f.mu.Lock()
	f.asked, f.at = append(f.asked, day), append(f.at, time.Now())
	f.mu.Unlock()
	select {
	case <-time.After(f.delay):
	case <-ctx.Done():
		return nil, ctx.Err()
	}

	if f.err != nil {
		if err := f.err(day); err != nil {
			return nil, err
		}
	}

	return DayRates{"USD": "450"}, nil
}

func (f *fakeSource) count(day time.Time) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := 0
	for _, d := range f.asked {
		if d.Equal(day) {
			n++
		}
	}

	return n
}

// fakeStore: в истории не хватает только дней lost.
type fakeStore struct {
	mu    sync.Mutex
	lost  []time.Time
	saved map[time.Time]bool
}

func (f *fakeStore) Save(_ context.Context, day time.Time, _ DayRates) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.saved[day] = true
	return nil
}

func (f *fakeStore) Missing(context.Context, time.Time, time.Time) ([]time.Time, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.DeleteFunc(slices.Clone(f.lost), func(d time.Time) bool { return f.saved[d] }), nil
}

func runLoader(t *testing.T, src *fakeSource, lost []time.Time, body func(l *Loader, s *fakeStore)) {
	t.Helper()
	synctest.Test(t, func(t *testing.T) {
		store := &fakeStore{lost: lost, saved: map[time.Time]bool{}}
		l := NewLoader(src, store)
		ctx, cancel := context.WithCancel(t.Context())
		var wg sync.WaitGroup
		wg.Go(func() { l.Run(ctx) })
		synctest.Wait()
		body(l, store)
		cancel()
		wg.Wait() // остановка не ждёт очередь
	})
}

func (f *fakeSource) days() []time.Time {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.asked)
}

func (f *fakeStore) all() map[time.Time]bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return maps.Clone(f.saved)
}

// sleep ждёт и потом даёт загрузчику закончить всё, что он начал к этому моменту.
func sleep(d time.Duration) {
	time.Sleep(d)
	synctest.Wait()
}

func TestLoader_LoadsHistoryPolitely(t *testing.T) {
	src := &fakeSource{}
	lost := []time.Time{back(0), back(1), back(2), back(3)}
	runLoader(t, src, lost, func(_ *Loader, s *fakeStore) {
		sleep(10 * time.Second)
		require.Equal(t, lost, src.days())
		require.Len(t, s.all(), 4)
	})
	for i := 1; i < len(src.at); i++ {
		require.GreaterOrEqual(t, src.at[i].Sub(src.at[i-1]), bankPause)
	}
}

// День ждут 100 запросов, и он же стоит в очереди истории: поход один, и вне очереди.
func TestLoader_RequestedDayGoesFirstAndOnce(t *testing.T) {
	src := &fakeSource{delay: 200 * time.Millisecond}
	runLoader(t, src, []time.Time{back(0), back(1), back(2), back(3)}, func(l *Loader, _ *fakeStore) {
		var wg sync.WaitGroup
		for range 100 {
			wg.Go(func() { l.Request([]time.Time{back(3), back(0)}) }) // back(0) загружается прямо сейчас
		}

		wg.Wait()
		sleep(10 * time.Second)
		require.Equal(t, []time.Time{back(0), back(3), back(1), back(2)}, src.days())
	})
}

func TestLoader_WakesUpOnRequest(t *testing.T) {
	src := &fakeSource{}
	runLoader(t, src, nil, func(l *Loader, s *fakeStore) {
		sleep(time.Minute)
		require.Empty(t, src.days())
		l.Request([]time.Time{back(1000)})
		synctest.Wait()
		require.True(t, s.all()[back(1000)])
	})
}

// Банк лежит: паузы растут, остальные дни не пропадают, после починки всё догружается само.
func TestLoader_BankDown(t *testing.T) {
	var fixed time.Time
	src := &fakeSource{err: func(time.Time) error {
		if time.Now().Before(fixed) {
			return errors.New("connection refused")
		}

		return nil
	}}
	lost := []time.Time{back(0), back(1), back(2)}
	fixed = day0.Add(30 * time.Minute)
	runLoader(t, src, lost, func(_ *Loader, s *fakeStore) {
		sleep(30 * time.Minute)
		require.Empty(t, s.all())
		require.Len(t, src.days(), 3) // не долбим: следующая попытка при часовой проверке
		sleep(time.Hour)
		require.Len(t, s.all(), 3)
	})
}

// Один плохой день не мешает остальным.
func TestLoader_BrokenDayDoesNotBlock(t *testing.T) {
	src := &fakeSource{err: func(d time.Time) error {
		if d.Equal(back(0)) {
			return apperr.ErrBankBadReply
		}

		return nil
	}}
	runLoader(t, src, []time.Time{back(0), back(1)}, func(_ *Loader, s *fakeStore) {
		sleep(time.Minute)
		require.Equal(t, map[time.Time]bool{back(1): true}, s.all())
	})
}

// Пустой ответ не сохраняем и не переспрашиваем при каждом отчёте.
func TestLoader_EmptyDay(t *testing.T) {
	src := &fakeSource{err: func(time.Time) error { return apperr.ErrBankNoRates }}
	runLoader(t, src, nil, func(l *Loader, s *fakeStore) {
		for range 30 { // отчёт открывают каждую минуту
			l.Request([]time.Time{back(1)})
			sleep(time.Minute)
		}

		require.Equal(t, 1, src.count(back(1)))
		require.Empty(t, s.all())

		sleep(time.Hour)
		l.Request([]time.Time{back(1)})
		synctest.Wait()
		require.Equal(t, 2, src.count(back(1)))
	})
}
