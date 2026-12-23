package schema

import (
	"time"

	"github.com/aykokindwork/financier_tracker/internal/platform/apperr"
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

type CategoryTotalResponse struct {
	CategoryID int64  `json:"category_id"`
	Category   string `json:"category"`
	Kind       string `json:"kind"`
	Currency   string `json:"currency"`
	Total      int64  `json:"total"`
	Count      int64  `json:"count"`
}
