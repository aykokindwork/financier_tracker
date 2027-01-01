package schema

import (
	"github.com/aykokindwork/financier_tracker/internal/features/transaction/model"
	"github.com/aykokindwork/financier_tracker/internal/platform/web/httpx"
)

// ExportQuery: даты YYYY-MM-DD, обе необязательны.
type ExportQuery struct {
	From   string       `form:"from"`
	To     string       `form:"to"`
	Period model.Period `form:"-"`
}

func (q *ExportQuery) Validate() error {
	from, to, err := httpx.ParsePeriod(q.From, q.To)
	q.Period = model.Period{From: from, To: to}
	return err
}
