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
	From, To time.Time // To не входит
	Currency string
	Rate     RateMode
}

// Summary это период в одной валюте.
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
	ByCurrency  []CurrencyTotal // из чего сложился итог
	Unconverted []Unconverted
}

// CurrencyTotal это всё, что удалось перевести из одной валюты. Непереведённое лежит в Unconverted.
type CurrencyTotal struct {
	Currency                          string
	Income, Expense                   int64 // в Currency
	ConvertedIncome, ConvertedExpense int64 // в валюте отчёта
}

type Unconverted struct {
	CategoryTotal // в исходной валюте
	Reason        string
}

const (
	ReasonUnknownCurrency = "unknown_currency" // такой валюты в курсах нет
	ReasonUnavailable     = "rate_unavailable" // курсы за этот день пока не получены
)
