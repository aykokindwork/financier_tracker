package schema

import (
	"regexp"

	"github.com/aykokindwork/financier_tracker/internal/platform/app/apperr"
)

// CurrencyRe: код валюты, три заглавные буквы.
var CurrencyRe = regexp.MustCompile(`^[A-Z]{3}$`)

type RateQuery struct {
	From string `form:"from"`
	To   string `form:"to"`
}

func (q *RateQuery) Validate() error {
	if !CurrencyRe.MatchString(q.From) || !CurrencyRe.MatchString(q.To) {
		return apperr.ErrInvalidRateQuery
	}

	return nil
}
