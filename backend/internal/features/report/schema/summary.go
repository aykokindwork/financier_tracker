package schema

import (
	"strings"
	"time"

	ratemodel "github.com/aykokindwork/financier_tracker/internal/features/rate/model"
	"github.com/aykokindwork/financier_tracker/internal/features/report/model"
	"github.com/aykokindwork/financier_tracker/internal/platform/app/apperr"
	"github.com/aykokindwork/financier_tracker/internal/platform/web/httpx"
)

// SummaryQuery: либо месяц, либо обе даты YYYY-MM-DD, не больше года.
type SummaryQuery struct {
	Month    time.Time `form:"month" time_format:"2006-01" time_utc:"1"`
	From     string    `form:"from"`
	To       string    `form:"to"`
	Currency string    `form:"currency"`
	Rate     string    `form:"rate"`

	Start, End time.Time `form:"-"` // End не входит
}

func (q *SummaryQuery) Validate() error {
	q.Currency = strings.ToUpper(q.Currency)
	if !ratemodel.CurrencyRe.MatchString(q.Currency) {
		return apperr.ErrInvalidCurrency
	}

	if q.Rate == "" {
		q.Rate = string(model.RateHistorical)
	}

	if q.Rate != string(model.RateHistorical) && q.Rate != string(model.RateCurrent) {
		return apperr.ErrInvalidRateMode
	}

	return q.parsePeriod()
}

func (q *SummaryQuery) parsePeriod() error {
	byMonth := !q.Month.IsZero()
	if byMonth && q.From == "" && q.To == "" {
		q.Start, q.End = q.Month, q.Month.AddDate(0, 1, 0)
		return nil
	}

	if byMonth || q.From == "" || q.To == "" {
		return apperr.ErrPeriodRequired
	}

	start, end, err := httpx.ParsePeriod(q.From, q.To)
	if err != nil {
		return err
	}

	q.Start, q.End = *start, *end
	return httpx.CheckYear(q.Start, q.End)
}

type SummaryResponse struct {
	Month       string                `json:"month,omitempty"` // если спросили месяцем
	From        string                `json:"from" format:"date"`
	To          string                `json:"to" format:"date"`
	Currency    string                `json:"currency"`
	Rate        string                `json:"rate" enums:"historical,current"`
	RateDate    string                `json:"rate_date,omitempty" format:"date"`
	Complete    bool                  `json:"complete"`
	Stale       bool                  `json:"stale"`
	Totals      SummaryTotals         `json:"totals"`
	Compare     SummaryCompare        `json:"compare"`
	ByCurrency  []CurrencyResponse    `json:"by_currency"`
	Items       []SummaryItem         `json:"items"`
	Unconverted []UnconvertedResponse `json:"unconverted"`
}

type SummaryTotals struct {
	Income  int64 `json:"income"`
	Expense int64 `json:"expense"`
	Net     int64 `json:"net"`
}

type SummaryCompare struct {
	Rate     string        `json:"rate" enums:"historical,current"`
	RateDate string        `json:"rate_date,omitempty" format:"date"`
	Complete bool          `json:"complete"`
	Totals   SummaryTotals `json:"totals"`
}

type SummaryItem struct {
	CategoryID int64  `json:"category_id"`
	Category   string `json:"category"`
	Kind       string `json:"kind" enums:"income,expense"`
	Total      int64  `json:"total"`
	Count      int64  `json:"count"`
}

// CurrencyResponse: сколько было в исходной валюте и сколько из этого вышло в валюте отчёта.
type CurrencyResponse struct {
	Currency  string        `json:"currency"`
	Original  SummaryTotals `json:"original"`
	Converted SummaryTotals `json:"converted"`
}

type UnconvertedResponse struct {
	CategoryTotalResponse
	Reason string `json:"reason"`
}

func NewSummaryResponse(q SummaryQuery, s model.Summary) SummaryResponse {
	out := SummaryResponse{
		From:     q.Start.Format("2006-01-02"),
		To:       q.End.AddDate(0, 0, -1).Format("2006-01-02"),
		Currency: q.Currency,
		Rate:     string(s.Rate),
		RateDate: s.RateDate,
		Complete: s.Complete,
		Stale:    s.Stale,
		Totals:   newTotals(s.Income, s.Expense),
		Compare: SummaryCompare{
			Rate:     string(s.Compare.Rate),
			RateDate: s.Compare.RateDate,
			Complete: s.Compare.Complete,
			Totals:   newTotals(s.Compare.Income, s.Compare.Expense),
		},
		ByCurrency:  make([]CurrencyResponse, 0, len(s.ByCurrency)),
		Items:       make([]SummaryItem, 0, len(s.Items)),
		Unconverted: make([]UnconvertedResponse, 0, len(s.Unconverted)),
	}
	if !q.Month.IsZero() {
		out.Month = q.Month.Format("2006-01")
	}

	for _, c := range s.ByCurrency {
		out.ByCurrency = append(out.ByCurrency, CurrencyResponse{
			Currency:  c.Currency,
			Original:  newTotals(c.Income, c.Expense),
			Converted: newTotals(c.ConvertedIncome, c.ConvertedExpense),
		})
	}

	for _, it := range s.Items {
		out.Items = append(out.Items, SummaryItem{
			CategoryID: it.CategoryID, Category: it.Category, Kind: it.Kind, Total: it.Total, Count: it.Count,
		})
	}

	for _, u := range s.Unconverted {
		out.Unconverted = append(out.Unconverted, UnconvertedResponse{CategoryTotalResponse(u.CategoryTotal), u.Reason})
	}

	return out
}

func newTotals(income, expense int64) SummaryTotals {
	return SummaryTotals{Income: income, Expense: expense, Net: income - expense}
}
