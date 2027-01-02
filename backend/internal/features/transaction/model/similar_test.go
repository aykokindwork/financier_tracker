package model

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestFindSimilar(t *testing.T) {
	for name, tt := range map[string]struct {
		saved, added []Candidate
		ignored      []PairIDs
		want         map[int64]int64
	}{
		"руками и новая из выписки":       {[]Candidate{op(1, 10, "manual")}, []Candidate{op(-1, 11, "kaspi")}, nil, map[int64]int64{-1: 1}},
		"ничего похожего":                 {[]Candidate{op(1, 10, "manual")}, []Candidate{op(-1, 12, "kaspi")}, nil, map[int64]int64{}},
		"запись уже объяснена банком":     {[]Candidate{op(1, 10, "manual"), op(2, 10, "kaspi")}, []Candidate{op(-1, 10, "kaspi")}, nil, map[int64]int64{}},
		"с банком ответили: разные":       {[]Candidate{op(1, 10, "manual"), op(2, 10, "kaspi")}, []Candidate{op(-1, 10, "kaspi")}, []PairIDs{{1, 2}}, map[int64]int64{-1: 1}},
		"одна запись на две новые":        {[]Candidate{op(1, 10, "manual")}, []Candidate{op(-1, 10, "kaspi"), op(-2, 10, "kaspi")}, nil, map[int64]int64{-1: 1}},
		"тот же день важнее":              {[]Candidate{op(2, 11, "manual"), op(1, 10, "manual")}, []Candidate{op(-1, 10, "kaspi")}, nil, map[int64]int64{-1: 1}},
		"новые между собой не сравниваем": {nil, []Candidate{op(-1, 10, "kaspi"), op(-2, 10, "kaspi")}, nil, map[int64]int64{}},
	} {
		t.Run(name, func(t *testing.T) { require.Equal(t, tt.want, FindSimilar(tt.saved, tt.added, tt.ignored)) })
	}
}
