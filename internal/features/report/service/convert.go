package service

import (
	"cmp"
	"math/big"
	"slices"
	"time"

	ratemodel "github.com/aykokindwork/financier_tracker/internal/features/rate/model"
	"github.com/aykokindwork/financier_tracker/internal/features/report/model"
	"github.com/aykokindwork/financier_tracker/internal/platform/app/apperr"
)

// dayRates находит курсы для дня операции: таблицу и день в ней. ok=false: курсов пока нет.
type dayRates func(day time.Time) (table ratemodel.RateTable, rateDay string, ok bool)

// convert переводит суммы в currency. Считает точными дробями: float64 не хранит 512.30 точно.
// Строка отчёта округляется один раз, итог складывается из округлённых строк, поэтому они всегда сходятся.
func convert(rows []model.DayTotal, currency string, rates dayRates) (model.Converted, error) {
	type sum struct {
		model.CategoryTotal
		exact *big.Rat
	}
	type lostKey struct {
		category         int64
		currency, reason string
	}
	sums := map[int64]*sum{}
	parts := currencyParts{}
	lost := map[lostKey]*model.Unconverted{}
	for _, r := range rows {
		value, reason := toCurrency(r, currency, rates)
		if reason != "" {
			k := lostKey{r.CategoryID, r.Currency, reason}
			if lost[k] == nil {
				lost[k] = &model.Unconverted{CategoryTotal: head(r, r.Currency), Reason: reason}
			}

			lost[k].Total += r.Total
			lost[k].Count += r.Count
			continue
		}

		parts.add(r, value)
		s := sums[r.CategoryID]
		if s == nil {
			s = &sum{CategoryTotal: head(r, currency), exact: new(big.Rat)}
			sums[r.CategoryID] = s
		}

		s.exact.Add(s.exact, value)
		s.Count += r.Count
	}

	out := model.Converted{SummaryTotals: model.SummaryTotals{Complete: len(lost) == 0}}
	income, expense := new(big.Int), new(big.Int)
	for _, s := range sums {
		rounded := round(s.exact)
		if !rounded.IsInt64() {
			return model.Converted{}, apperr.ErrReportTooLarge
		}

		s.Total = rounded.Int64()
		out.Items = append(out.Items, s.CategoryTotal)
		if s.Kind == "income" {
			income.Add(income, rounded)
		} else {
			expense.Add(expense, rounded)
		}
	}

	if !income.IsInt64() || !expense.IsInt64() {
		return model.Converted{}, apperr.ErrReportTooLarge
	}

	out.Income, out.Expense = income.Int64(), expense.Int64()
	var err error
	if out.ByCurrency, err = parts.totals(); err != nil {
		return model.Converted{}, err
	}

	for _, l := range lost {
		out.Unconverted = append(out.Unconverted, *l)
	}

	slices.SortFunc(out.Items, compareTotals)
	slices.SortFunc(out.Unconverted, func(a, b model.Unconverted) int {
		return cmp.Or(cmp.Compare(a.Currency, b.Currency), compareTotals(a.CategoryTotal, b.CategoryTotal), cmp.Compare(a.Reason, b.Reason))
	})
	return out, nil
}

// currencyParts копит суммы по исходной валюте и виду операции.
type currencyParts map[partKey]*part

type partKey struct{ currency, kind string }

type part struct{ original, converted *big.Rat }

func (p currencyParts) add(r model.DayTotal, converted *big.Rat) {
	k := partKey{r.Currency, r.Kind}
	if p[k] == nil {
		p[k] = &part{new(big.Rat), new(big.Rat)}
	}

	p[k].original.Add(p[k].original, new(big.Rat).SetInt64(r.Total))
	p[k].converted.Add(p[k].converted, converted)
}

// totals округляет каждую валюту отдельно, поэтому с общим итогом они могут разойтись на несколько тиынов.
func (p currencyParts) totals() ([]model.CurrencyTotal, error) {
	byCode := map[string]*model.CurrencyTotal{}
	for k, v := range p {
		original, converted := round(v.original), round(v.converted)
		if !original.IsInt64() || !converted.IsInt64() {
			return nil, apperr.ErrReportTooLarge
		}

		t := byCode[k.currency]
		if t == nil {
			t = &model.CurrencyTotal{Currency: k.currency}
			byCode[k.currency] = t
		}

		if k.kind == "income" {
			t.Income, t.ConvertedIncome = original.Int64(), converted.Int64()
		} else {
			t.Expense, t.ConvertedExpense = original.Int64(), converted.Int64()
		}
	}

	out := make([]model.CurrencyTotal, 0, len(byCode))
	for _, t := range byCode {
		out = append(out, *t)
	}

	slices.SortFunc(out, func(a, b model.CurrencyTotal) int { return cmp.Compare(a.Currency, b.Currency) })
	return out, nil
}

// toCurrency переводит одну сумму. Непустой reason: не получилось и почему.
func toCurrency(r model.DayTotal, currency string, rates dayRates) (value *big.Rat, reason string) {
	value = new(big.Rat).SetInt64(r.Total)
	if r.Currency == currency {
		return value, ""
	}

	table, day, ok := rates(r.Day)
	if !ok {
		return nil, model.ReasonUnavailable
	}

	from, okFrom := table.Unit(day, r.Currency)
	to, okTo := table.Unit(day, currency)
	if !okFrom || !okTo {
		return nil, model.ReasonUnknownCurrency
	}

	value.Mul(value, from) // в тенге
	return shorten(value.Quo(value, to)), ""
}

// precision: 12 знаков после запятой.
var precision = new(big.Int).Exp(big.NewInt(10), big.NewInt(12), nil)

// shorten укорачивает дробь после деления на курс. Без этого знаменатель суммы растёт с каждым днём,
// и отчёт за год считался бы секунды. На итог это не влияет: он округляется до целых тиынов.
func shorten(r *big.Rat) *big.Rat {
	if r.IsInt() {
		return r
	}

	n := round(new(big.Rat).Mul(r, new(big.Rat).SetInt(precision)))
	return new(big.Rat).SetFrac(n, precision)
}

// round округляет до целого, половина вверх. Суммы операций всегда положительные.
func round(r *big.Rat) *big.Int {
	n := new(big.Int).Mul(r.Num(), big.NewInt(2))
	n.Add(n, r.Denom())
	return n.Quo(n, new(big.Int).Mul(r.Denom(), big.NewInt(2)))
}

func head(r model.DayTotal, currency string) model.CategoryTotal {
	return model.CategoryTotal{CategoryID: r.CategoryID, Category: r.Category, Kind: r.Kind, Currency: currency}
}

// compareTotals: вид, потом сумма по убыванию, потом категория.
func compareTotals(a, b model.CategoryTotal) int {
	return cmp.Or(cmp.Compare(a.Kind, b.Kind), cmp.Compare(b.Total, a.Total), cmp.Compare(a.CategoryID, b.CategoryID))
}
