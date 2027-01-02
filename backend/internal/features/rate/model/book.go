package model

import "time"

// Book это курсы на нужные дни и последний известный. Пустая Book отвечает, что курсов нет.
type Book struct {
	Past, Now RateTable
	Today     time.Time
}

// On возвращает таблицу и день в ней, по которому переводить операцию за day.
func (b Book) On(day time.Time) (table RateTable, rateDay string, ok bool) {
	if day.After(b.Today) { // операция с будущей датой: берём последний известный курс
		return b.Latest()
	}

	rateDay, ok = b.Past.Nearest(day)
	return b.Past, rateDay, ok
}

// Latest возвращает последний известный курс.
func (b Book) Latest() (table RateTable, rateDay string, ok bool) {
	rateDay, ok = b.Now.Nearest(b.Today)
	return b.Now, rateDay, ok
}

// Stale: сервис курсов отдал не самые свежие данные.
func (b Book) Stale() bool { return b.Past.Stale || b.Now.Stale }
