package kaspifile

import (
	"regexp"
	"strings"
	"time"
)

var dateInLabelRe = regexp.MustCompile(`[0-9]{2}\.[0-9]{2}\.[0-9]{2}`)

// summary это таблица «Краткое содержание операций» из шапки.
type summary struct {
	balances []int64     // остаток на начало и на конец
	days     []time.Time // их даты; без даты в подписи день нулевой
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

		if strings.Contains(label, lang.balance) {
			day, err := time.Parse("02.01.06", dateInLabelRe.FindString(label))
			if err != nil {
				day = time.Time{}
			}

			s.balances = append(s.balances, amount)
			s.days = append(s.days, day)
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

// period возвращает nil, если операции с итогами не сошлись или в шапке нет дат: такому остатку верить нельзя.
func period(s summary, totals *Totals) *Period {
	if totals == nil || !totals.Match || s.days[0].IsZero() || s.days[1].Before(s.days[0]) {
		return nil
	}

	return &Period{Opening: s.balances[0], From: s.days[0], To: s.days[1]}
}
