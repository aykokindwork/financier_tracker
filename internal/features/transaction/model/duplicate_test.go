package model

import (
	"cmp"
	"fmt"
	"math/rand/v2"
	"slices"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func match(ops []Candidate, ignored ...PairIDs) (pairs []PairIDs) {
	m := NewMatcher(ignored)
	for _, c := range ops {
		if p, ok := m.Add(c); ok {
			pairs = append(pairs, p.PairIDs)
		}
	}

	return pairs
}

func op(id, day int64, origin string) Candidate {
	return Candidate{ID: id, Day: day, Like: Likeness{1, "expense", 800}, Origin: origin}
}

func TestMatcher(t *testing.T) {
	other := op(2, 10, "kaspi")
	other.Like.Amount++
	for name, tt := range map[string]struct {
		ops     []Candidate
		ignored []PairIDs
		want    []PairIDs
	}{
		"руками и в выписке":            {[]Candidate{op(1, 10, "manual"), op(2, 10, "kaspi")}, nil, []PairIDs{{1, 2}}},
		"банк провёл на следующий день": {[]Candidate{op(2, 11, "kaspi"), op(1, 10, "manual")}, nil, []PairIDs{{1, 2}}},
		"через день уже не дубль":       {[]Candidate{op(2, 12, "kaspi"), op(1, 10, "manual")}, nil, nil},
		"другая сумма":                  {[]Candidate{op(1, 10, "manual"), other}, nil, nil},
		"два автобуса в выписке":        {[]Candidate{op(1, 10, "kaspi"), op(2, 10, "kaspi")}, nil, nil},
		"два автобуса и там и там":      {[]Candidate{op(1, 10, "manual"), op(2, 10, "manual"), op(3, 10, "kaspi"), op(4, 10, "kaspi")}, nil, []PairIDs{{2, 3}, {1, 4}}},
		"два файла":                     {[]Candidate{op(1, 10, "import:a"), op(2, 10, "import:b")}, nil, []PairIDs{{1, 2}}},
		"ответили: разные":              {[]Candidate{op(1, 10, "manual"), op(2, 10, "kaspi")}, []PairIDs{{1, 2}}, nil},
		"разные, но есть и настоящий":   {[]Candidate{op(1, 10, "manual"), op(2, 10, "kaspi"), op(3, 10, "kaspi")}, []PairIDs{{1, 2}}, []PairIDs{{1, 3}}},
		"обед каждый день": {[]Candidate{
			op(6, 13, "kaspi"), op(3, 12, "manual"), op(5, 12, "kaspi"), op(2, 11, "manual"), op(4, 11, "kaspi"), op(1, 10, "manual"),
		}, nil, []PairIDs{{3, 6}, {2, 5}, {1, 4}}},
	} {
		t.Run(name, func(t *testing.T) { require.Equal(t, tt.want, match(tt.ops, tt.ignored...)) })
	}
}

// Случайные наборы: пары только правильные, операция в одной паре, и ни одной возможной пары не пропущено.
func TestMatcher_Random(t *testing.T) {
	for round := range 2000 {
		ops := make([]Candidate, 2+rand.IntN(30))
		for i := range ops {
			ops[i] = op(int64(i+1), rand.Int64N(6), []string{"manual", "kaspi", "import:a", "import:b"}[rand.IntN(4)])
			ops[i].Like.Amount = rand.Int64N(3)
		}

		ignored := map[PairIDs]bool{}
		var list []PairIDs
		for range rand.IntN(20) {
			a, b := 1+rand.Int64N(int64(len(ops))), 1+rand.Int64N(int64(len(ops)))
			if p := NewPairIDs(a, b); a != b && !ignored[p] {
				ignored[p], list = true, append(list, p)
			}
		}

		byID := slices.Clone(ops)
		slices.SortFunc(ops, func(a, b Candidate) int {
			return cmp.Or(cmp.Compare(a.Like.Amount, b.Like.Amount), cmp.Compare(b.Day, a.Day), cmp.Compare(b.ID, a.ID))
		})
		pairs, used := match(ops, list...), map[int64]bool{}
		for _, p := range pairs {
			require.False(t, used[p.First] || used[p.Second] || ignored[p], "%d: %v", round, p)
			require.True(t, byID[p.First-1].Similar(byID[p.Second-1]))
			used[p.First], used[p.Second] = true, true
		}

		for i, a := range ops {
			for _, b := range ops[i+1:] {
				missed := !used[a.ID] && !used[b.ID] && a.Similar(b) && !ignored[NewPairIDs(a.ID, b.ID)]
				require.False(t, missed, "%d: пропущены %v и %v", round, a, b)
			}
		}

		require.Equal(t, pairs, match(ops, list...)) // повтор даёт те же пары
	}
}

// Накрутка: полмиллиона одинаковых операций за день. Сравнивать каждую с каждой нельзя.
func TestMatcher_ManyEqual(t *testing.T) {
	start := time.Now()
	m := NewMatcher(nil)
	for i := range int64(500_000) {
		_, ok := m.Add(op(i+1, 10, "manual"))
		require.False(t, ok)
	}

	for i := range int64(1000) {
		m.Add(op(1_000_000+i, 10, fmt.Sprint("import:", i)))
	}

	require.Less(t, time.Since(start), 10*time.Second)
}
