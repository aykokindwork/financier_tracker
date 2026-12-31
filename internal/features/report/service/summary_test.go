package service

import (
	"context"
	"errors"
	"fmt"
	"math"
	"math/big"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	ratemodel "github.com/aykokindwork/financier_tracker/internal/features/rate/model"
	"github.com/aykokindwork/financier_tracker/internal/features/report/model"
	"github.com/aykokindwork/financier_tracker/internal/platform/app/apperr"
)

func rat(s string) *big.Rat {
	r, ok := new(big.Rat).SetString(s)
	if !ok {
		panic(s)
	}

	return r
}

func table(days map[string]map[string]string) ratemodel.RateTable {
	t := ratemodel.RateTable{Base: "KZT", Days: map[string]map[string]*big.Rat{}, Complete: true}
	for day, rates := range days {
		t.Days[day] = map[string]*big.Rat{}
		for code, v := range rates {
			t.Days[day][code] = rat(v)
		}
	}

	return t
}

func onDay(t ratemodel.RateTable) dayRates {
	return func(day time.Time) (ratemodel.RateTable, string, bool) {
		_, ok := t.Days[day.Format(ratemodel.DayLayout)]
		return t, day.Format(ratemodel.DayLayout), ok
	}
}

func spent(day string, category int64, currency string, total int64) model.DayTotal {
	d, err := time.Parse(ratemodel.DayLayout, day)
	if err != nil {
		panic(err)
	}

	return model.DayTotal{Day: d, CategoryID: category, Category: "c", Kind: "expense", Currency: currency, Total: total, Count: 1}
}

func TestConvert_Amounts(t *testing.T) {
	rates := onDay(table(map[string]map[string]string{"2020-12-01": {"USD": "512.30", "EUR": "600", "UZS": "0.0374", "TWO": "2", "HALF": "0.5"}}))
	for _, tt := range []struct {
		amount   int64
		from, to string
		want     int64
	}{
		{2000, "USD", "KZT", 1024600},
		{333, "USD", "KZT", 170596}, // 170595.9
		{100, "USD", "USD", 100},
		{1000000, "KZT", "USD", 1952},    // 1951.98
		{10000, "USD", "EUR", 8538},      // 8538.33, через тенге
		{10000000, "UZS", "KZT", 374000}, // курс банка за 100 сумов уже поделён
		{1, "HALF", "KZT", 1},            // ровно половина: вверх
		{1, "KZT", "TWO", 1},
		{1, "KZT", "USD", 0}, // меньше половины минимальной единицы
	} {
		got, err := convert([]model.DayTotal{spent("2020-12-01", 1, tt.from, tt.amount)}, tt.to, rates)
		require.NoError(t, err)
		require.True(t, got.Complete)
		require.Equal(t, tt.want, got.Items[0].Total, "%d %s→%s", tt.amount, tt.from, tt.to)
	}
}

// Округляем категорию один раз: десять раз по 0.4 это 4, а не 0.
func TestConvert_RoundsOncePerCategory(t *testing.T) {
	days := map[string]map[string]string{}
	var rows []model.DayTotal
	for i := range 10 {
		day := fmt.Sprintf("2020-12-%02d", i+1)
		days[day] = map[string]string{"X": "0.4"}
		rows = append(rows, spent(day, 1, "X", 1), spent(day, 2, "X", 1))
	}

	got, err := convert(rows, "KZT", onDay(table(days)))
	require.NoError(t, err)
	require.Len(t, got.Items, 2)
	require.EqualValues(t, 4, got.Items[0].Total)
	require.EqualValues(t, 10, got.Items[0].Count)
	require.EqualValues(t, 8, got.Expense) // итог равен сумме строк
}

func TestConvert_Overflow(t *testing.T) {
	rates := onDay(table(map[string]map[string]string{"2020-12-01": {"USD": "500"}}))
	_, err := convert([]model.DayTotal{spent("2020-12-01", 1, "USD", math.MaxInt64)}, "KZT", rates)
	require.ErrorIs(t, err, apperr.ErrReportTooLarge)

	// Каждая строка влезает, а итог нет.
	_, err = convert([]model.DayTotal{spent("2020-12-01", 1, "KZT", math.MaxInt64), spent("2020-12-01", 2, "KZT", 1)}, "KZT", rates)
	require.ErrorIs(t, err, apperr.ErrReportTooLarge)
}

func TestConvert_Unconverted(t *testing.T) {
	rates := onDay(table(map[string]map[string]string{"2020-12-01": {"USD": "500"}}))
	rows := []model.DayTotal{
		spent("2020-12-01", 1, "KZT", 100), spent("2020-12-01", 1, "ZZZ", 7), spent("2020-12-01", 1, "ZZZ", 3), spent("2020-12-02", 1, "USD", 5),
	}
	got, err := convert(rows, "KZT", rates)
	require.NoError(t, err)
	require.False(t, got.Complete)
	require.EqualValues(t, 100, got.Expense)
	require.Len(t, got.Unconverted, 2)
	require.Equal(t, "USD", got.Unconverted[0].Currency)
	require.Equal(t, model.ReasonUnavailable, got.Unconverted[0].Reason)
	require.Equal(t, "ZZZ", got.Unconverted[1].Currency)
	require.Equal(t, model.ReasonUnknownCurrency, got.Unconverted[1].Reason)
	require.EqualValues(t, 10, got.Unconverted[1].Total)

	got, err = convert(rows, "ZZZ", rates) // целевой валюты нет в курсах
	require.NoError(t, err)
	require.EqualValues(t, 10, got.Expense) // то, что уже в ней
	require.Len(t, got.Unconverted, 2)

	got, err = convert(nil, "KZT", rates)
	require.NoError(t, err)
	require.True(t, got.Complete)
	require.Empty(t, got.Items)
}

type fakeDays []model.DayTotal

func (f fakeDays) ByDay(context.Context, int64, time.Time, time.Time) ([]model.DayTotal, error) {
	return f, nil
}

type fakeMonths struct {
	tables map[string]ratemodel.RateTable
	calls  chan string
}

func (f fakeMonths) Month(_ context.Context, day time.Time) (ratemodel.RateTable, error) {
	key := day.Format("2006-01")
	f.calls <- key
	t, ok := f.tables[key]
	if !ok {
		return ratemodel.RateTable{}, errors.New("down")
	}

	return t, nil
}

func summary(t *testing.T, rows []model.DayTotal, month string, mode model.RateMode, tables map[string]ratemodel.RateTable) (model.Summary, int) {
	t.Helper()
	m, err := time.Parse("2006-01", month)
	require.NoError(t, err)
	rates := fakeMonths{tables: tables, calls: make(chan string, 10)}
	got, err := NewSummaryService(fakeDays(rows), rates).Summary(ctx, 1, model.SummaryQuery{Month: m, Currency: "KZT", Rate: mode})
	require.NoError(t, err)
	return got, len(rates.calls)
}

// Аня: 100 000 ₸ и 100 $ год назад. Курсы настоящие, Нацбанка.
func TestSummary_TwoRates(t *testing.T) {
	now := time.Now().UTC()
	today, thisMonth := now.Format(ratemodel.DayLayout), now.Format("2006-01")
	rows := []model.DayTotal{spent("2020-12-31", 1, "KZT", 10000000), spent("2020-12-31", 1, "USD", 10000)}
	tables := map[string]ratemodel.RateTable{
		"2020-12": table(map[string]map[string]string{"2020-12-31": {"USD": "502.57"}}),
		thisMonth: table(map[string]map[string]string{today: {"USD": "452.45"}}),
	}

	got, _ := summary(t, rows, "2020-12", model.RateHistorical, tables)
	require.True(t, got.Complete)
	require.EqualValues(t, 15025700, got.Expense)
	require.Empty(t, got.RateDate)
	require.Equal(t, model.SummaryTotals{Rate: model.RateCurrent, RateDate: today, Complete: true, Expense: 14524500}, got.Compare)

	got, _ = summary(t, rows, "2020-12", model.RateCurrent, tables)
	require.EqualValues(t, 14524500, got.Expense)
	require.Equal(t, today, got.RateDate)
	require.EqualValues(t, 15025700, got.Compare.Expense)

	// Текущих курсов нет: исторический итог полный, сравнение честно помечено.
	delete(tables, thisMonth)
	got, _ = summary(t, rows, "2020-12", model.RateHistorical, tables)
	require.True(t, got.Complete)
	require.False(t, got.Compare.Complete)

	// Нет никаких курсов: тенге всё равно посчитаны.
	got, _ = summary(t, rows, "2020-12", model.RateHistorical, nil)
	require.False(t, got.Complete)
	require.EqualValues(t, 10000000, got.Expense)
	require.Len(t, got.Unconverted, 1)
}

func TestSummary_NoRatesNeeded(t *testing.T) {
	got, calls := summary(t, []model.DayTotal{spent("2020-12-31", 1, "KZT", 5)}, "2020-12", model.RateHistorical, nil)
	require.True(t, got.Complete)
	require.True(t, got.Compare.Complete)
	require.Zero(t, calls)
}

func TestSummary_FutureOperationUsesLatestRate(t *testing.T) {
	now := time.Now().UTC()
	future := now.AddDate(1, 0, 0)
	tables := map[string]ratemodel.RateTable{now.Format("2006-01"): table(map[string]map[string]string{
		"2000-01-01": {"USD": "1"}, now.Format(ratemodel.DayLayout): {"USD": "450"},
	})}
	got, calls := summary(t, []model.DayTotal{spent(future.Format(ratemodel.DayLayout), 1, "USD", 2)},
		future.Format("2006-01"), model.RateHistorical, tables)
	require.True(t, got.Complete)
	require.EqualValues(t, 900, got.Expense)
	require.Equal(t, 1, calls) // за будущим месяцем не ходим
}

func TestSummary_Stale(t *testing.T) {
	month := time.Now().UTC().Format("2006-01")
	old := table(map[string]map[string]string{time.Now().UTC().Format(ratemodel.DayLayout): {"USD": "450"}})
	old.Stale = true
	got, _ := summary(t, []model.DayTotal{spent("2020-12-31", 1, "USD", 5)}, "2020-12", model.RateCurrent,
		map[string]ratemodel.RateTable{month: old})
	require.True(t, got.Stale)
}

// Курса на день нет: берём ближайший из семи дней до него и помечаем отчёт.
func TestSummary_NearestEarlierRate(t *testing.T) {
	rates := map[string]ratemodel.RateTable{"2020-12": table(map[string]map[string]string{"2020-11-28": {"USD": "400"}, "2020-12-20": {"USD": "500"}})}
	for _, tt := range []struct {
		day      string
		want     int64
		complete bool
		stale    bool
	}{
		{"2020-12-20", 1000, true, false},
		{"2020-12-27", 1000, true, true},
		{"2020-12-28", 0, false, false}, // восемь дней: уже слишком давно
		{"2020-12-19", 0, false, false}, // более поздний курс не берём
		{"2020-12-05", 800, true, true}, // курс из прошлого месяца
	} {
		got, _ := summary(t, []model.DayTotal{spent(tt.day, 1, "USD", 2)}, "2020-12", model.RateHistorical, rates)
		require.Equal(t, tt.want, got.Expense, tt.day)
		require.Equal(t, tt.complete, got.Complete, tt.day)
		require.Equal(t, tt.stale, got.Stale, tt.day)
	}
}
