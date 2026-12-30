package kaspifile

import "strings"

// summary это таблица «Краткое содержание операций» из шапки.
type summary struct {
	balances []int64 // остаток на начало и на конец
	byType   map[Type]int64
}

func parseSummary(lines []line, lang language) summary {
	s := summary{byType: map[Type]int64{}}
	inside := false
	for _, l := range lines {
		label := l.cells[0].text
		if strings.HasPrefix(label, lang.summaryHeader) {
			inside = true
			continue
		}

		if !inside || len(l.cells) < 2 {
			continue
		}

		c := l.cells[1]
		if c.x < summaryAmountColumn || c.x >= summaryEnd {
			continue
		}

		amount, err := parseAmount(c.text)
		if err != nil {
			continue
		}

		if strings.HasPrefix(label, lang.balance) {
			s.balances = append(s.balances, amount)
		} else if t, ok := lang.summary[label]; ok {
			s.byType[t] = amount
		}
	}

	return s
}

// compare возвращает nil, если в шапке нет обоих остатков и сверять не с чем.
func compare(s summary, sums map[Type]int64) *Totals {
	if len(s.balances) != 2 {
		return nil
	}

	t := Totals{Expected: s.balances[1] - s.balances[0]}
	for _, v := range sums {
		t.Actual += v
	}

	t.Match = t.Actual == t.Expected
	for typ, want := range s.byType {
		if sums[typ] != want {
			t.Match = false
		}
	}

	return &t
}
