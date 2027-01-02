package model

import (
	"cmp"
	"slices"
)

// Откуда пришла операция.
const (
	SourceManual = "manual"
	SourceKaspi  = "kaspi"
	SourceCSV    = "csv"
)

// Candidate это операция для поиска дублей: только то, что сравниваем.
type Candidate struct {
	ID     int64
	Day    int64 // номер дня по UTC
	Like   Likeness
	Origin string // у каждого CSV-файла своё значение
}

// Likeness должно совпасть полностью.
type Likeness struct {
	AccountID int64
	Kind      string
	Amount    int64
}

// Similar: всё совпало, дни соседние, а пришли операции из разных мест.
// Две одинаковые строки одной выписки это две настоящие покупки.
func (c Candidate) Similar(o Candidate) bool {
	return c.ID != o.ID && c.Like == o.Like && c.Origin != o.Origin && max(c.Day-o.Day, o.Day-c.Day) <= 1
}

// PairIDs это номера операций пары, First меньше Second.
type PairIDs struct{ First, Second int64 }

func NewPairIDs(a, b int64) PairIDs { return PairIDs{min(a, b), max(a, b)} }

// Duplicate это пара похожих операций.
type Duplicate struct{ First, Second SourcedTransaction }

type SourcedTransaction struct {
	Transaction
	Source string
}

// Pair это найденная пара, Day это день более новой операции.
type Pair struct {
	PairIDs
	Day int64
}

// Matcher собирает пары за один проход. Операции идут группами с одинаковым Likeness, внутри группы
// от новых к старым. Каждая операция входит не больше чем в одну пару.
// В памяти только текущий день группы и следующий за ним.
type Matcher struct {
	ignored map[PairIDs]struct{}
	like    Likeness
	day     int64
	same    waiting // операции текущего дня без пары
	next    waiting // следующего дня
	seq     int
}

// waiting делит операции по источнику: свои пропускаем сразу все, а не по одной.
type waiting map[string][]waitingOp

type waitingOp struct {
	id  int64
	seq int
}

func NewMatcher(ignored []PairIDs) *Matcher {
	m := &Matcher{ignored: make(map[PairIDs]struct{}, len(ignored)), same: waiting{}, next: waiting{}}
	for _, p := range ignored {
		m.ignored[p] = struct{}{}
	}

	return m
}

// Add принимает следующую операцию и возвращает пару, если нашлась.
func (m *Matcher) Add(c Candidate) (Pair, bool) {
	if c.Like != m.like || c.Day != m.day {
		m.next = waiting{}
		if c.Like == m.like && c.Day == m.day-1 {
			m.next = m.same
		}

		m.same, m.like, m.day = waiting{}, c.Like, c.Day
	}

	if id, ok := m.take(m.same, c); ok { // тот же день надёжнее соседнего
		return Pair{NewPairIDs(c.ID, id), c.Day}, true
	}

	if id, ok := m.take(m.next, c); ok {
		return Pair{NewPairIDs(c.ID, id), c.Day + 1}, true
	}

	m.seq++
	m.same[c.Origin] = append(m.same[c.Origin], waitingOp{c.ID, m.seq})
	return Pair{}, false
}

// take забирает ближайшую по времени операцию из другого источника.
func (m *Matcher) take(w waiting, c Candidate) (int64, bool) {
	var origin string
	best, bestSeq := -1, 0
	for o, ops := range w {
		if o == c.Origin {
			continue
		}

		for i := len(ops) - 1; i >= 0 && ops[i].seq > bestSeq; i-- {
			if _, skip := m.ignored[NewPairIDs(c.ID, ops[i].id)]; !skip {
				origin, best, bestSeq = o, i, ops[i].seq
				break
			}
		}
	}

	if best < 0 {
		return 0, false
	}

	id := w[origin][best].id
	w[origin] = slices.Delete(w[origin], best, best+1)
	return id, true
}

// Newest оставляет limit самых новых пар.
func Newest(pairs []Pair, limit int) []Pair {
	slices.SortFunc(pairs, func(a, b Pair) int {
		return cmp.Or(cmp.Compare(b.Day, a.Day), cmp.Compare(b.Second, a.Second))
	})
	return pairs[:min(limit, len(pairs))]
}
