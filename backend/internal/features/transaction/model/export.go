package model

import "time"

// Period: From включительно, To нет. nil: граница не задана.
type Period struct {
	From, To *time.Time
}

// ExportQuery: с Currency обе границы периода заданы.
type ExportQuery struct {
	Period   Period
	Currency string // пусто: без пересчёта
}

// ExportRow это операция с названиями вместо номеров.
type ExportRow struct {
	OccurredAt  time.Time
	Account     string
	Currency    string
	Kind        string
	Category    string
	Amount      int64
	Description string

	TransferAccount *string // второй счёт перевода
}
