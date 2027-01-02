package schema

import (
	"time"

	"github.com/aykokindwork/financier_tracker/internal/platform/web/httpx"
)

type ReportQuery struct {
	From  string     `form:"from"`
	To    string     `form:"to"`
	Start *time.Time `form:"-"`
	End   *time.Time `form:"-"`
}

func (q *ReportQuery) Validate() (err error) {
	q.Start, q.End, err = httpx.ParseMoments(q.From, q.To)
	return err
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
