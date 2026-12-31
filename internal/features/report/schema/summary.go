package schema

import (
	"strings"
	"time"

	rateschema "github.com/aykokindwork/financier_tracker/internal/features/rate/schema"
	"github.com/aykokindwork/financier_tracker/internal/features/report/model"
	"github.com/aykokindwork/financier_tracker/internal/platform/app/apperr"
)

type SummaryQuery struct {
	Month    time.Time `form:"month" binding:"required" time_format:"2006-01" time_utc:"1"`
	Currency string    `form:"currency"`
	Rate     string    `form:"rate"`
}

func (q *SummaryQuery) Validate() error {
	q.Currency = strings.ToUpper(q.Currency)
	if !rateschema.CurrencyRe.MatchString(q.Currency) {
		return apperr.ErrInvalidCurrency
	}

	if q.Rate == "" {
		q.Rate = string(model.RateHistorical)
	}

	if q.Rate != string(model.RateHistorical) && q.Rate != string(model.RateCurrent) {
		return apperr.ErrInvalidRateMode
	}

	return nil
}

type SummaryResponse struct {
	Month       string                `json:"month"`
	Currency    string                `json:"currency"`
	Rate        string                `json:"rate"`
	RateDate    string                `json:"rate_date,omitempty"`
	Complete    bool                  `json:"complete"`
	Stale       bool                  `json:"stale"`
	Totals      SummaryTotals         `json:"totals"`
	Compare     SummaryCompare        `json:"compare"`
	Items       []SummaryItem         `json:"items"`
	Unconverted []UnconvertedResponse `json:"unconverted"`
}

type SummaryTotals struct {
	Income  int64 `json:"income"`
	Expense int64 `json:"expense"`
	Net     int64 `json:"net"`
}

type SummaryCompare struct {
	Rate     string        `json:"rate"`
	RateDate string        `json:"rate_date,omitempty"`
	Complete bool          `json:"complete"`
	Totals   SummaryTotals `json:"totals"`
}

type SummaryItem struct {
	CategoryID int64  `json:"category_id"`
	Category   string `json:"category"`
	Kind       string `json:"kind"`
	Total      int64  `json:"total"`
	Count      int64  `json:"count"`
}

type UnconvertedResponse struct {
	CategoryTotalResponse
	Reason string `json:"reason"`
}

func NewSummaryResponse(q SummaryQuery, s model.Summary) SummaryResponse {
	out := SummaryResponse{
		Month:    q.Month.Format("2006-01"),
		Currency: q.Currency,
		Rate:     string(s.Rate),
		RateDate: s.RateDate,
		Complete: s.Complete,
		Stale:    s.Stale,
		Totals:   newTotals(s.SummaryTotals),
		Compare: SummaryCompare{
			Rate:     string(s.Compare.Rate),
			RateDate: s.Compare.RateDate,
			Complete: s.Compare.Complete,
			Totals:   newTotals(s.Compare),
		},
		Items:       make([]SummaryItem, 0, len(s.Items)),
		Unconverted: make([]UnconvertedResponse, 0, len(s.Unconverted)),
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

func newTotals(t model.SummaryTotals) SummaryTotals {
	return SummaryTotals{Income: t.Income, Expense: t.Expense, Net: t.Income - t.Expense}
}
