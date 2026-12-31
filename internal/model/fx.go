package model

import (
	"math/big"
	"time"
)

const (
	DayLayout    = "2006-01-02"
	RateLookback = 7 // на сколько дней назад можно взять курс, если на нужный день его нет
)

// RateTable это курсы за период. После создания не меняется: одну таблицу читают много запросов сразу.
type RateTable struct {
	Base     string                         // валюта, к которой даны курсы
	Days     map[string]map[string]*big.Rat // день → код → сколько Base стоит одна единица
	Complete bool                           // есть все дни, какие уже могут быть
	Stale    bool                           // обновить не удалось, отдаём старую
}

// Unit возвращает стоимость одной единицы валюты в Base. ok=false: в этот день валюты нет.
func (t RateTable) Unit(day, code string) (value *big.Rat, ok bool) {
	if code == t.Base {
		return big.NewRat(1, 1), true
	}

	value, ok = t.Days[day][code]
	return value, ok
}

// Nearest возвращает day, а если курсов на него нет, ближайший из RateLookback дней до него.
func (t RateTable) Nearest(day time.Time) (found string, ok bool) {
	for i := range RateLookback + 1 {
		found = day.AddDate(0, 0, -i).Format(DayLayout)
		if len(t.Days[found]) > 0 {
			return found, true
		}
	}

	return "", false
}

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
