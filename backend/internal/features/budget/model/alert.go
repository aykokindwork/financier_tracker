package model

import "time"

// Alert это предупреждение: за Month потратили больше лимита.
// LimitAmount и Spent такие, какими были в момент предупреждения.
type Alert struct {
	CategoryID  int64
	Category    string
	Month       time.Time
	Currency    string
	LimitAmount int64
	Spent       int64
	CreatedAt   time.Time
}

// MonthOf возвращает первый день месяца по UTC.
func MonthOf(t time.Time) time.Time {
	t = t.UTC()
	return time.Date(t.Year(), t.Month(), 1, 0, 0, 0, 0, time.UTC)
}
