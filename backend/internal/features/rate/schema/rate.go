package schema

import (
	"github.com/aykokindwork/financier_tracker/internal/features/rate/model"
	"github.com/aykokindwork/financier_tracker/internal/platform/app/apperr"
)

type RateQuery struct {
	From string `form:"from"`
	To   string `form:"to"`
}

func (q *RateQuery) Validate() error {
	if !model.CurrencyRe.MatchString(q.From) || !model.CurrencyRe.MatchString(q.To) {
		return apperr.ErrInvalidRateQuery
	}

	return nil
}

// RateResponse: курс строкой, чтобы не потерять знаки после запятой.
type RateResponse struct {
	From string `json:"from"`
	To   string `json:"to"`
	Rate string `json:"rate"`
}
