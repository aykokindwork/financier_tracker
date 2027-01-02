package ratesvc

import (
	"context"
	"errors"
	"log/slog"
	"sync"
	"time"

	"github.com/aykokindwork/financier_tracker/internal/platform/app/apperr"
	"github.com/aykokindwork/financier_tracker/internal/platform/app/backoff"
)

const (
	bankPause     = 500 * time.Millisecond // не чаще 2 запросов в секунду: банк нам ничего не должен
	historyDays   = 365
	rescanEvery   = time.Hour
	retryAfterErr = time.Minute
	retryEmpty    = time.Hour // курсов на дату нет: возможно, появятся позже
)

type daySource interface {
	Day(ctx context.Context, day time.Time) (DayRates, error)
}

type dayStore interface {
	Save(ctx context.Context, day time.Time, rates DayRates) error
	Missing(ctx context.Context, from, to time.Time) ([]time.Time, error)
}

type priority int

const (
	history priority = iota + 1 // догрузка фоном
	urgent                      // этот день ждёт пользователь
)

// Loader загружает курсы по одному дню. Очередь одна и горутина одна, поэтому один день
// не запрашивается дважды, сколько бы запросов его ни ждало.
type Loader struct {
	bank  daySource
	store dayStore
	fails backoff.Policy // пауза, когда банк не отвечает

	mu      sync.Mutex
	urgent  []time.Time
	history []time.Time
	queued  map[time.Time]priority  // день в очереди или загружается прямо сейчас
	retryAt map[time.Time]time.Time // раньше этого времени день не пробуем
	wake    chan struct{}
}

func NewLoader(bank daySource, store dayStore) *Loader {
	return &Loader{
		bank: bank, store: store,
		fails:   backoff.Policy{Base: time.Second, Max: time.Minute},
		queued:  map[time.Time]priority{},
		retryAt: map[time.Time]time.Time{},
		wake:    make(chan struct{}, 1),
	}
}

// Request просит загрузить дни вне очереди. Не ждёт загрузки.
func (l *Loader) Request(days []time.Time) {
	l.add(days, urgent)
	select {
	case l.wake <- struct{}{}:
	default: // уже разбудили
	}
}

func (l *Loader) add(days []time.Time, p priority) {
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, day := range days {
		if l.queued[day] >= p || time.Now().Before(l.retryAt[day]) {
			continue
		}

		// День мог уже стоять в history. Старую запись не ищем: next её пропустит.
		l.queued[day] = p
		if p == urgent {
			l.urgent = append(l.urgent, day)
		} else {
			l.history = append(l.history, day)
		}
	}
}

func (l *Loader) next() (time.Time, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, queue := range []*[]time.Time{&l.urgent, &l.history} {
		for len(*queue) > 0 {
			day := (*queue)[0]
			*queue = (*queue)[1:]
			if l.queued[day] != 0 { // иначе уже загружен через другую очередь
				return day, true
			}
		}
	}

	return time.Time{}, false
}

// done снимает день с учёта. retry: через сколько его можно пробовать снова, 0 если загружен.
func (l *Loader) done(day time.Time, retry time.Duration) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.queued, day)
	delete(l.retryAt, day)
	if retry > 0 {
		l.retryAt[day] = time.Now().Add(retry)
	}
}

// Run загружает дни, пока не отменят ctx. При запуске и раз в час ищет пропуски за год:
// так появляется и сегодняшний курс, и всё, что не удалось загрузить раньше.
func (l *Loader) Run(ctx context.Context) {
	ticker := time.NewTicker(rescanEvery)
	defer ticker.Stop()
	l.rescan(ctx)

	fails := 0
	for {
		day, ok := l.next()
		if !ok {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				l.rescan(ctx)
			case <-l.wake:
			}

			continue
		}

		err := l.load(ctx, day)
		if ctx.Err() != nil {
			return
		}

		if err != nil {
			fails++
			slog.Warn("load rates", "day", day.Format(dayLayout), "err", err)
			if l.fails.Wait(ctx, fails) != nil {
				return
			}

			continue
		}

		fails = 0
		select {
		case <-ctx.Done():
			return
		case <-time.After(bankPause):
		}
	}
}

func (l *Loader) load(ctx context.Context, day time.Time) error {
	rates, err := l.bank.Day(ctx, day)
	if errors.Is(err, apperr.ErrBankNoRates) {
		bankRequests.WithLabelValues("empty").Inc()
		l.done(day, retryEmpty)
		return nil
	}

	if err != nil {
		bankRequests.WithLabelValues("error").Inc()
		l.done(day, retryAfterErr)
		return err
	}

	bankRequests.WithLabelValues("ok").Inc()
	if err := l.store.Save(ctx, day, rates); err != nil {
		l.done(day, retryAfterErr)
		return err
	}

	l.done(day, 0)
	return nil
}

func (l *Loader) rescan(ctx context.Context) {
	to := today()
	days, err := l.store.Missing(ctx, to.AddDate(0, 0, -historyDays), to)
	if err != nil {
		if ctx.Err() == nil {
			slog.Error("find missing rates", "err", err)
		}

		return
	}

	if len(days) > 0 {
		slog.Info("rates to load", "days", len(days))
	}

	l.add(days, history)
}
