package model

import "time"

type KaspiOperation struct {
	Row         int
	OccurredAt  time.Time
	Kind        string
	Amount      int64
	Type        string
	Description string
	Category    string // предложенная, может ещё не существовать
	Duplicate   bool   // уже сохранена прошлым импортом
	SimilarTo   int64  // номер похожей операции, записанной раньше; 0: такой нет
}

type KaspiTotals struct {
	Expected int64
	Actual   int64
	Match    bool
}

// KaspiBalance сравнивает остаток на конец дня Date по выписке и по операциям счёта.
type KaspiBalance struct {
	Date           time.Time
	Statement      int64
	Account        int64
	OpeningUpdated bool // точка отсчёта взята из этой выписки
}

// KaspiPreview это результат разбора выписки без записи в базу.
type KaspiPreview struct {
	TotalRows  int
	Pending    int
	Failed     int
	Similar    int
	Errors     []ImportRowError // не больше 100 первых; Failed считает все
	Totals     *KaspiTotals     // nil, если итогов в выписке нет
	Operations []KaspiOperation
	Balance    *KaspiBalance // nil: сравнить не с чем
}
