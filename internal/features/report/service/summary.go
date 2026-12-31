package service

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"go.opentelemetry.io/otel/attribute"

	ratemodel "github.com/aykokindwork/financier_tracker/internal/features/rate/model"
	"github.com/aykokindwork/financier_tracker/internal/features/report/model"
	"github.com/aykokindwork/financier_tracker/internal/platform/observability/tracing"
)

type DayTotalsRepo interface {
	ByDay(ctx context.Context, userID int64, from, to time.Time) ([]model.DayTotal, error)
}

type MonthRates interface {
	Month(ctx context.Context, day time.Time) (ratemodel.RateTable, error)
}

// SummaryService собирает отчёт за месяц в одной валюте.
type SummaryService struct {
	repo  DayTotalsRepo
	rates MonthRates
}

func NewSummaryService(repo DayTotalsRepo, rates MonthRates) *SummaryService {
	return &SummaryService{repo: repo, rates: rates}
}

func (s *SummaryService) Summary(ctx context.Context, userID int64, q model.SummaryQuery) (model.Summary, error) {
	rows, err := s.repo.ByDay(ctx, userID, q.Month, q.Month.AddDate(0, 1, 0))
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

// tables берёт курсы за месяц отчёта и за текущий месяц, одновременно. Нет курсов это не ошибка:
// отчёт получится неполным. Ошибка возвращается, только если сам запрос отменён.
func (s *SummaryService) tables(
	ctx context.Context, rows []model.DayTotal, q model.SummaryQuery,
) (past, now ratemodel.RateTable, err error) {
	if countOther(rows, q.Currency) == 0 { // всё уже в нужной валюте
		return past, now, nil
	}

	load := func(day time.Time, out *ratemodel.RateTable) {
		table, err := s.rates.Month(ctx, day)
		if err != nil {
			if ctx.Err() == nil {
				slog.WarnContext(ctx, "no rates for report", "month", day.Format("2006-01"), "err", err)
			}

			return
		}

		*out = table
	}

	current := time.Now().UTC()
	var wg sync.WaitGroup
	wg.Go(func() { load(current, &now) })
	if q.Month.Before(current) { // за будущий месяц курсов ещё нет
		wg.Go(func() { load(q.Month, &past) })
	}

	wg.Wait()
	return past, now, ctx.Err()
}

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
