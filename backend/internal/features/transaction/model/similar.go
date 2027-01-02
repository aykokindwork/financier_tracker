package model

import (
	"cmp"
	"slices"
)

// FindSimilar говорит, какие из новых операций похожи на уже сохранённые: номер новой -> номер сохранённой.
// У новых номера временные, отрицательные. saved идут в порядке для Matcher.
func FindSimilar(saved, added []Candidate, ignored []PairIDs) map[int64]int64 {
	// Сохранённая, у которой уже есть пара, занята: новая такая же это ещё одна покупка.
	busy := map[int64]struct{}{}
	m := NewMatcher(ignored)
	for _, c := range saved {
		if p, ok := m.Add(c); ok {
			busy[p.First], busy[p.Second] = struct{}{}, struct{}{}
		}
	}

	all := make([]Candidate, 0, len(saved)+len(added))
	for _, c := range saved {
		if _, ok := busy[c.ID]; !ok {
			all = append(all, c)
		}
	}

	all = append(all, added...)
	slices.SortStableFunc(all, func(a, b Candidate) int {
		return cmp.Or(
			cmp.Compare(a.Like.AccountID, b.Like.AccountID),
			cmp.Compare(a.Like.Kind, b.Like.Kind),
			cmp.Compare(a.Like.Amount, b.Like.Amount),
			cmp.Compare(b.Day, a.Day),
		)
	})

	out := map[int64]int64{}
	m = NewMatcher(ignored)
	for _, c := range all {
		if p, ok := m.Add(c); ok {
			out[p.First] = p.Second
		}
	}

	return out
}
