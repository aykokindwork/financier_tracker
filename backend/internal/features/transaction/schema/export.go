package schema

import (
	"strings"

	ratemodel "github.com/aykokindwork/financier_tracker/internal/features/rate/model"
	"github.com/aykokindwork/financier_tracker/internal/features/transaction/model"
	"github.com/aykokindwork/financier_tracker/internal/platform/app/apperr"
	"github.com/aykokindwork/financier_tracker/internal/platform/web/httpx"
)

// ExportQuery: даты YYYY-MM-DD, обе необязательны. С currency нужны обе и не больше года.
type ExportQuery struct {
	From     string `form:"from"`
	To       string `form:"to"`
	Currency string `form:"currency"`

	Export model.ExportQuery `form:"-"`
}

func (q *ExportQuery) Validate() error {
	from, to, err := httpx.ParsePeriod(q.From, q.To)
	if err != nil {
		return err
	}

	q.Export = model.ExportQuery{Period: model.Period{From: from, To: to}, Currency: strings.ToUpper(q.Currency)}
	if q.Currency == "" {
		return nil
	}

	if !ratemodel.CurrencyRe.MatchString(q.Export.Currency) {
		return apperr.ErrInvalidCurrency
	}

	if from == nil || to == nil {
		return apperr.ErrExportPeriodRequired
	}

	return httpx.CheckYear(*from, *to)
}
