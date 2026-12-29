package schema

import (
	"regexp"

	"github.com/aykokindwork/financier_tracker/internal/platform/app/apperr"
)

var currencyRe = regexp.MustCompile(`^[A-Z]{3}$`)

type RateQuery struct {
	From string `form:"from"`
	To   string `form:"to"`
}

func (q *RateQuery) Validate() error {
	if !currencyRe.MatchString(q.From) || !currencyRe.MatchString(q.To) {
		return apperr.ErrInvalidRateQuery
	}

	return nil
}
