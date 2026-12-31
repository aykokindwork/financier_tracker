package model

import "time"

// TotalDelta это поправка к одной строке monthly_totals.
type TotalDelta struct {
	UserID     int64
	AccountID  int64
	CategoryID int64
	OccurredAt time.Time
	Amount     int64
	Count      int64
}
