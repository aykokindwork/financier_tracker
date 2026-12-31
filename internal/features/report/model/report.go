package model

import "time"

type ReportFilter struct {
	From *time.Time
	To   *time.Time
}

type CategoryTotal struct {
	CategoryID int64
	Category   string
	Kind       string
	Currency   string
	Total      int64
	Count      int64
}
