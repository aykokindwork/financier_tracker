package model

// Budget это лимит расходов на категорию в месяц.
type Budget struct {
	CategoryID int64
	Currency   string
	Amount     int64
}

// Status это лимит и сколько по нему потрачено за месяц. Потраченное нигде не хранится, его считает запрос.
type Status struct {
	Budget
	Category string
	Spent    int64
}

// Left меньше нуля, если лимит превышен.
func (s Status) Left() int64 { return s.Amount - s.Spent }

func (s Status) Exceeded() bool { return s.Spent > s.Amount }
