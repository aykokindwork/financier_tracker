// Package ratesvc это сервис курсов: забирает их у Нацбанка, хранит и отдаёт по HTTP.
// О пользователях и операциях он не знает.
package ratesvc

import "time"

const (
	baseCurrency = "KZT" // Нацбанк даёт курсы к тенге
	dayLayout    = "2006-01-02"
	maxPeriod    = 40 // дней в одном запросе: месяц и неделя до него
)

// firstDay: раньше этой даты курсы не запрашиваем.
var firstDay = time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC)

// DayRates это курсы за один день: код валюты и сколько тенге стоит одна единица.
type DayRates map[string]string

// today это текущий день по UTC, как и во всём приложении.
func today() time.Time {
	return time.Now().UTC().Truncate(24 * time.Hour)
}

// eachDay вызывает fn для каждого дня от from до to включительно.
func eachDay(from, to time.Time, fn func(day time.Time)) {
	for d := from; !d.After(to); d = d.AddDate(0, 0, 1) {
		fn(d)
	}
}
