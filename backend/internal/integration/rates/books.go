package rates

import (
	"context"
	"log/slog"
	"maps"
	"slices"
	"sync"
	"time"

	"golang.org/x/sync/errgroup"

	ratemodel "github.com/aykokindwork/financier_tracker/internal/features/rate/model"
)

const (
	LoadWait     = 7 * time.Second // сколько ждать курсы, дальше работаем без них
	loadParallel = 4               // месяцев загружаем сразу
)

// MonthSource отдаёт курсы за месяц, обычно это Cache.
type MonthSource interface {
	Month(ctx context.Context, day time.Time) (ratemodel.RateTable, error)
}

// Books собирает курсы за несколько месяцев.
type Books struct{ src MonthSource }

func NewBooks(src MonthSource) *Books { return &Books{src: src} }

// Load загружает курсы за месяцы, в которые попадают days, и за текущий. Нет курсов это не ошибка.
// Ошибка возвращается, только если сам запрос отменён.
func (b *Books) Load(ctx context.Context, days []time.Time) (ratemodel.Book, error) {
	today := time.Now().UTC()
	months := map[string]time.Time{monthKey(today): today}
	for _, day := range days {
		if !day.After(today) { // за будущие дни курсов ещё нет
			months[monthKey(day)] = day
		}
	}

	// Предел общий: год не должен ждать упавший сервис курсов дольше, чем месяц.
	wait, cancel := context.WithTimeout(ctx, LoadWait)
	defer cancel()
	var mu sync.Mutex
	loaded := map[string]ratemodel.RateTable{}
	var g errgroup.Group
	g.SetLimit(loadParallel)
	for key, day := range months {
		g.Go(func() error {
			table, err := b.src.Month(wait, day)
			if err != nil {
				if ctx.Err() == nil {
					slog.WarnContext(ctx, "no rates", "month", key, "err", err)
				}

				return nil
			}

			mu.Lock()
			defer mu.Unlock()
			loaded[key] = table
			return nil
		})
	}

	_ = g.Wait() // ошибок не бывает: месяц без курсов просто не попал в loaded
	return ratemodel.Book{
		Past:  ratemodel.Merge(slices.Collect(maps.Values(loaded))),
		Now:   loaded[monthKey(today)],
		Today: today,
	}, ctx.Err()
}

func monthKey(day time.Time) string { return day.Format("2006-01") }
