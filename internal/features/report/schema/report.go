package schema

import (
	"time"

	"github.com/aykokindwork/financier_tracker/internal/platform/app/apperr"
)

type ReportQuery struct {
	From *time.Time `form:"from"`
	To   *time.Time `form:"to"`
}

func (q *ReportQuery) Validate() error {
	if q.From != nil && q.To != nil && q.From.After(*q.To) {
		return apperr.ErrInvalidPeriod
	}

	return nil
}

type MonthlyReportQuery struct {
	Month time.Time `form:"month" binding:"required" time_format:"2006-01" time_utc:"1"`
}

func (q *MonthlyReportQuery) Validate() error {
	return nil
}

type CategoryTotalResponse struct {
	CategoryID int64  `json:"category_id"`
	Category   string `json:"category"`
	Kind       string `json:"kind" enums:"income,expense"`
	Currency   string `json:"currency"`
	Total      int64  `json:"total"`
	Count      int64  `json:"count"`
}
