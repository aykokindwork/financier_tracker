package service

import (
	"context"
	"log/slog"
	"maps"
	"slices"
	"sync"
	"time"

	"go.opentelemetry.io/otel/attribute"
	"golang.org/x/sync/errgroup"

	ratemodel "github.com/aykokindwork/financier_tracker/internal/features/rate/model"
	"github.com/aykokindwork/financier_tracker/internal/features/report/model"
	"github.com/aykokindwork/financier_tracker/internal/platform/observability/tracing"
)

const (
	ratesWait     = 7 * time.Second // сколько ждать курсы, дальше отвечаем без них
	ratesParallel = 4               // месяцев курсов загружаем сразу
)

type DayTotalsRepo interface {
	ByDay(ctx context.Context, userID int64, from, to time.Time) ([]model.DayTotal, error)
}

type MonthRates interface {
	Month(ctx context.Context, day time.Time) (ratemodel.RateTable, error)
}

// SummaryService собирает отчёт за период в одной валюте.
type SummaryService struct {
	repo  DayTotalsRepo
	rates MonthRates
}

func NewSummaryService(repo DayTotalsRepo, rates MonthRates) *SummaryService {
	return &SummaryService{repo: repo, rates: rates}
}

func (s *SummaryService) Summary(ctx context.Context, userID int64, q model.SummaryQuery) (model.Summary, error) {
	rows, err := s.repo.ByDay(ctx, userID, q.From, q.To)
	if err != nil {
		return model.Summary{}, err
	}

	past, now, err := s.tables(ctx, rows, q)
	if err != nil {
		return model.Summary{}, err
	}

	_, end := tracing.Start(ctx, "report.convert")
	out, err := summarize(rows, q, past, now)
	end(err, attribute.Int("rows", len(rows)), attribute.Int("currencies", countOther(rows, q.Currency)), attribute.Bool("complete", out.Complete))
	return out, err
}

func summarize(rows []model.DayTotal, q model.SummaryQuery, past, now ratemodel.RateTable) (model.Summary, error) {
	today := time.Now().UTC()
	latest, hasLatest := now.Nearest(today)
	current := func(time.Time) (ratemodel.RateTable, string, bool) { return now, latest, hasLatest }

	nearby := false // хотя бы раз взяли курс соседнего дня
	historical := func(day time.Time) (ratemodel.RateTable, string, bool) {
		if day.After(today) { // операция с будущей датой: берём последний известный курс
			return current(day)
		}

		found, ok := past.Nearest(day)
		nearby = nearby || ok && found != day.Format(ratemodel.DayLayout)
		return past, found, ok
	}

	calc := func(mode model.RateMode) (model.Converted, error) {
		rates := historical
		if mode == model.RateCurrent {
			rates = current
		}

		c, err := convert(rows, q.Currency, rates)
		c.Rate = mode
		if mode == model.RateCurrent {
			c.RateDate = latest
		}

		return c, err
	}

	chosen, err := calc(q.Rate)
	if err != nil {
		return model.Summary{}, err
	}

	other, err := calc(q.Rate.Other())
	if err != nil {
		return model.Summary{}, err
	}

	return model.Summary{Converted: chosen, Compare: other.SummaryTotals, Stale: past.Stale || now.Stale || nearby}, nil
}

// tables берёт курсы за все месяцы, где есть что переводить, и за текущий. Нет курсов это не ошибка:
// отчёт получится неполным. Ошибка возвращается, только если сам запрос отменён.
func (s *SummaryService) tables(
	ctx context.Context, rows []model.DayTotal, q model.SummaryQuery,
) (past, now ratemodel.RateTable, err error) {
	if countOther(rows, q.Currency) == 0 { // всё уже в нужной валюте
		return past, now, nil
	}

	today := time.Now().UTC()
	months := map[string]time.Time{monthKey(today): today}
	for _, r := range rows {
		if r.Currency != q.Currency && !r.Day.After(today) { // за будущие дни курсов ещё нет
			months[monthKey(r.Day)] = r.Day
		}
	}

	// Предел общий: отчёт за год не должен ждать упавший сервис курсов дольше, чем отчёт за месяц.
	wait, cancel := context.WithTimeout(ctx, ratesWait)
	defer cancel()
	var mu sync.Mutex
	loaded := map[string]ratemodel.RateTable{}
	var g errgroup.Group
	g.SetLimit(ratesParallel)
	for key, day := range months {
		g.Go(func() error {
			table, err := s.rates.Month(wait, day)
			if err != nil {
				if ctx.Err() == nil {
					slog.WarnContext(ctx, "no rates for report", "month", key, "err", err)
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
	return ratemodel.Merge(slices.Collect(maps.Values(loaded))), loaded[monthKey(today)], ctx.Err()
}

func monthKey(day time.Time) string { return day.Format("2006-01") }

// countOther считает валюты, которые надо переводить.
func countOther(rows []model.DayTotal, currency string) int {
	other := map[string]bool{}
	for _, r := range rows {
		if r.Currency != currency {
			other[r.Currency] = true
		}
	}

	return len(other)
}
