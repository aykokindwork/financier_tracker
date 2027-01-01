package schema

import (
	"time"

	"github.com/aykokindwork/financier_tracker/internal/features/transaction/model"
	"github.com/aykokindwork/financier_tracker/internal/platform/app/apperr"
)

// ExportQuery: даты YYYY-MM-DD, обе входят в период. Дни считаем по UTC.
type ExportQuery struct {
	From   string       `form:"from"`
	To     string       `form:"to"`
	Period model.Period `form:"-"`
}

func (q *ExportQuery) Validate() error {
	from, err := parseDay(q.From)
	if err != nil {
		return err
	}

	to, err := parseDay(q.To)
	if err != nil {
		return err
	}

	if from != nil && to != nil && from.After(*to) {
		return apperr.ErrInvalidPeriod
	}

	if to != nil {
		next := to.AddDate(0, 0, 1)
		to = &next
	}

	q.Period = model.Period{From: from, To: to}
	return nil
}

func parseDay(s string) (*time.Time, error) {
	if s == "" {
		return nil, nil // дату не прислали, это не ошибка
	}

	day, err := time.Parse("2006-01-02", s)
	if err != nil {
		return nil, apperr.ErrInvalidDay
	}

	return &day, nil
}
