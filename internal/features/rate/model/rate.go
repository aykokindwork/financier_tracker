package model

import (
	"maps"
	"math/big"
	"regexp"
	"time"
)

const (
	DayLayout    = "2006-01-02"
	RateLookback = 7 // на сколько дней назад можно взять курс, если на нужный день его нет
)

// CurrencyRe: код валюты, три заглавные буквы.
var CurrencyRe = regexp.MustCompile(`^[A-Z]{3}$`)

// RateTable это курсы за период. После создания не меняется: одну таблицу читают много запросов сразу.
type RateTable struct {
	Base     string                         // валюта, к которой даны курсы
	Days     map[string]map[string]*big.Rat // день → код → сколько Base стоит одна единица
	Complete bool                           // есть все дни, какие уже могут быть
	Stale    bool                           // обновить не удалось, отдаём старую
}

// Merge собирает несколько таблиц в одну новую. Исходные не меняет: их читают и другие запросы.
func Merge(tables []RateTable) RateTable {
	out := RateTable{Days: map[string]map[string]*big.Rat{}, Complete: true}
	for _, t := range tables {
		if t.Base == "" { // таких старых курсов в сервисе нет
			continue
		}

		out.Base = t.Base
		out.Complete = out.Complete && t.Complete
		out.Stale = out.Stale || t.Stale
		maps.Copy(out.Days, t.Days)
	}

	return out
}

// Unit возвращает стоимость одной единицы валюты в Base. ok=false: в этот день валюты нет.
func (t RateTable) Unit(day, code string) (value *big.Rat, ok bool) {
	if code == t.Base {
		return big.NewRat(1, 1), true
	}

	value, ok = t.Days[day][code]
	return value, ok
}

// Cross возвращает, сколько to стоит одна единица from. ok=false: одной из валют в этот день нет.
func (t RateTable) Cross(day, from, to string) (rate *big.Rat, ok bool) {
	f, okFrom := t.Unit(day, from)
	u, okTo := t.Unit(day, to)
	if !okFrom || !okTo {
		return nil, false
	}

	return new(big.Rat).Quo(f, u), true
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
