package service

import (
	"context"
	"time"

	"go.opentelemetry.io/otel/attribute"

	ratemodel "github.com/aykokindwork/financier_tracker/internal/features/rate/model"
	"github.com/aykokindwork/financier_tracker/internal/features/report/model"
	"github.com/aykokindwork/financier_tracker/internal/platform/observability/tracing"
)

type DayTotalsRepo interface {
	ByDay(ctx context.Context, userID int64, from, to time.Time) ([]model.DayTotal, error)
}

// RateBooks загружает курсы на нужные дни.
type RateBooks interface {
	Load(ctx context.Context, days []time.Time) (ratemodel.Book, error)
}

// SummaryService собирает отчёт за период в одной валюте.
type SummaryService struct {
	repo  DayTotalsRepo
	rates RateBooks
}

func NewSummaryService(repo DayTotalsRepo, rates RateBooks) *SummaryService {
	return &SummaryService{repo: repo, rates: rates}
}

func (s *SummaryService) Summary(ctx context.Context, userID int64, q model.SummaryQuery) (model.Summary, error) {
	rows, err := s.repo.ByDay(ctx, userID, q.From, q.To)
	if err != nil {
		return model.Summary{}, err
	}

	book, err := s.loadBook(ctx, rows, q.Currency)
	if err != nil {
		return model.Summary{}, err
	}

	_, end := tracing.Start(ctx, "report.convert")
	out, err := summarize(rows, q, book)
	end(err, attribute.Int("rows", len(rows)), attribute.Int("currencies", countOther(rows, q.Currency)), attribute.Bool("complete", out.Complete))
	return out, err
}

func summarize(rows []model.DayTotal, q model.SummaryQuery, book ratemodel.Book) (model.Summary, error) {
	_, latest, _ := book.Latest()
	current := func(time.Time) (ratemodel.RateTable, string, bool) { return book.Latest() }

	nearby := false // хотя бы раз взяли курс соседнего дня
	today := time.Now().UTC()
	historical := func(day time.Time) (ratemodel.RateTable, string, bool) {
		table, found, ok := book.On(day)
		nearby = nearby || ok && !day.After(today) && found != day.Format(ratemodel.DayLayout)
		return table, found, ok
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

	return model.Summary{Converted: chosen, Compare: other.SummaryTotals, Stale: book.Stale() || nearby}, nil
}

// loadBook берёт курсы только за месяцы, где есть что переводить.
func (s *SummaryService) loadBook(ctx context.Context, rows []model.DayTotal, currency string) (ratemodel.Book, error) {
	var days []time.Time
	for _, r := range rows {
		if r.Currency != currency {
			days = append(days, r.Day)
		}
	}

	if len(days) == 0 { // всё уже в нужной валюте
		return ratemodel.Book{}, nil
	}

	return s.rates.Load(ctx, days)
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
