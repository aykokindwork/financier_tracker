package rates

import (
	"context"
	"math/rand/v2"
	"sync"
	"time"

	"golang.org/x/sync/singleflight"

	ratemodel "github.com/aykokindwork/financier_tracker/internal/features/rate/model"
	"github.com/aykokindwork/financier_tracker/internal/platform/observability/metrics"
)

const (
	staleFor      = 24 * time.Hour   // столько старая таблица ещё годится, если новой не получить
	staleWait     = time.Second      // сколько ждём новую, когда есть старая
	tripTimeout   = 7 * time.Second  // весь поход: 3 попытки по 2 с и паузы
	incompleteTTL = 10 * time.Second // дни ещё загружаются, скоро спросим снова
	maxMonths     = 120
)

// firstDay: более старых курсов в сервисе нет.
var firstDay = time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC)

type tableSource interface {
	Table(ctx context.Context, from, to time.Time) (ratemodel.RateTable, error)
}

// Cache помнит курсы по месяцам. Клиент о нём не знает: это обёртка снаружи.
type Cache struct {
	src    tableSource
	ttl    time.Duration
	app    context.Context // отменяется при остановке приложения
	flight singleflight.Group

	mu     sync.Mutex
	months map[string]*entry
}

type entry struct {
	table      ratemodel.RateTable
	loadedAt   time.Time
	freshUntil time.Time // ноль: без срока, прошлое уже не изменится
	usedAt     time.Time
}

func NewCache(app context.Context, src tableSource, ttl time.Duration) *Cache {
	return &Cache{
		src:    src,
		ttl:    ttl,
		app:    app,
		months: map[string]*entry{},
	}
}

// Month возвращает курсы за месяц, в который попадает day, и за неделю до него:
// первого числа утром своих курсов у месяца ещё нет.
func (c *Cache) Month(ctx context.Context, day time.Time) (ratemodel.RateTable, error) {
	month := monthStart(day)
	if month.Before(firstDay) {
		return ratemodel.RateTable{}, nil
	}

	key := month.Format("2006-01")
	old, fresh := c.get(key)
	if fresh {
		return hit(old.table, "fresh"), nil
	}

	// DoChan не ждёт, а сразу отдаёт канал. Поход один на всех, кто пришёл за этим месяцем.
	result := c.flight.DoChan(key, func() (any, error) { return c.load(ctx, key, month) })

	usable := old != nil && time.Since(old.loadedAt) < staleFor
	var timeout <-chan time.Time // nil: этот случай в select никогда не сработает
	if usable {
		timeout = time.After(staleWait)
	}

	select {
	case <-ctx.Done(): // ушёл только этот клиент, поход продолжается для остальных
		return ratemodel.RateTable{}, ctx.Err()
	case <-timeout: // поход не бросаем, он обновит кэш для следующих
		return stale(old.table), nil
	case r := <-result:
		if r.Err == nil {
			table := r.Val.(ratemodel.RateTable)
			if old == nil {
				return hit(table, "miss"), nil
			}

			return hit(table, "refreshed"), nil
		}

		if usable {
			return stale(old.table), nil
		}

		metrics.RatesCache.WithLabelValues("error").Inc()
		return ratemodel.RateTable{}, r.Err
	}
}

// load это общий поход в сервис.
func (c *Cache) load(ctx context.Context, key string, month time.Time) (ratemodel.RateTable, error) {
	// Пока мы шли сюда, предыдущий поход мог закончиться.
	if e, fresh := c.get(key); fresh {
		return e.table, nil
	}

	// Свой контекст. WithoutCancel отвязывает поход от клиента, который случайно оказался первым:
	// закроет он вкладку, и ошибку получили бы все. Трейс при этом сохраняется.
	trip, cancel := context.WithTimeout(context.WithoutCancel(ctx), tripTimeout)
	defer cancel()
	defer context.AfterFunc(c.app, cancel)() // остановка приложения прерывает и поход

	from := month.AddDate(0, 0, -ratemodel.RateLookback)
	if from.Before(firstDay) {
		from = firstDay
	}

	table, err := c.src.Table(trip, from, monthEnd(month))
	if err != nil {
		return ratemodel.RateTable{}, err
	}

	c.put(key, table, c.freshUntil(month, table))
	return table, nil
}

func (c *Cache) freshUntil(month time.Time, table ratemodel.RateTable) time.Time {
	now := time.Now()
	_, ended := table.Days[monthEnd(month).Format(ratemodel.DayLayout)]
	switch {
	case !table.Complete:
		return now.Add(min(c.ttl, incompleteTTL))
	case ended:
		return time.Time{} // есть все дни до последнего. На часы не смотрим: у сервисов они могут расходиться
	default:
		return now.Add(c.ttl - rand.N(c.ttl/10+1)) // jitter
	}
}

func (c *Cache) get(key string) (e *entry, fresh bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	e = c.months[key]
	if e == nil {
		return nil, false
	}

	now := time.Now()
	e.usedAt = now
	copied := *e // наружу отдаём копию: оригинал меняют под замком
	return &copied, e.freshUntil.IsZero() || now.Before(e.freshUntil)
}

func (c *Cache) put(key string, table ratemodel.RateTable, freshUntil time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	now := time.Now()
	c.months[key] = &entry{table: table, loadedAt: now, freshUntil: freshUntil, usedAt: now}
	if len(c.months) <= maxMonths {
		return
	}

	oldest := key
	for k, e := range c.months {
		if e.usedAt.Before(c.months[oldest].usedAt) {
			oldest = k
		}
	}

	delete(c.months, oldest)
}

func hit(table ratemodel.RateTable, result string) ratemodel.RateTable {
	metrics.RatesCache.WithLabelValues(result).Inc()
	return table
}

func stale(table ratemodel.RateTable) ratemodel.RateTable {
	table.Stale = true // table это копия, в кэше признак не меняется
	return hit(table, "stale")
}

func monthStart(day time.Time) time.Time {
	day = day.UTC()
	return time.Date(day.Year(), day.Month(), 1, 0, 0, 0, 0, time.UTC)
}

func monthEnd(month time.Time) time.Time {
	return month.AddDate(0, 1, -1)
}
