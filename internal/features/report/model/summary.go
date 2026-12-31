package model

import "time"

// DayTotal это сумма операций за один день в одной категории и валюте.
type DayTotal struct {
	Day        time.Time
	CategoryID int64
	Category   string
	Kind       string
	Currency   string
	Total      int64
	Count      int64
}

type RateMode string

const (
	RateHistorical RateMode = "historical" // курс на день операции
	RateCurrent    RateMode = "current"    // последний известный курс
)

// Other возвращает второй режим, для сравнения.
func (m RateMode) Other() RateMode {
	if m == RateCurrent {
		return RateHistorical
	}

	return RateCurrent
}

type SummaryQuery struct {
	Month    time.Time
	Currency string
	Rate     RateMode
}

// Summary это месяц в одной валюте.
type Summary struct {
	Converted               // по выбранному курсу
	Compare   SummaryTotals // итоги по второму курсу
	Stale     bool          // курсы не самые свежие, суммы ещё могут уточниться
}

type SummaryTotals struct {
	Rate     RateMode
	RateDate string // только для RateCurrent
	Complete bool
	Income   int64
	Expense  int64
}

type Converted struct {
	SummaryTotals
	Items       []CategoryTotal // Currency везде целевая
	Unconverted []Unconverted
}

type Unconverted struct {
	CategoryTotal // в исходной валюте
	Reason        string
}

const (
	ReasonUnknownCurrency = "unknown_currency" // такой валюты в курсах нет
	ReasonUnavailable     = "rate_unavailable" // курсы за этот день пока не получены
)
