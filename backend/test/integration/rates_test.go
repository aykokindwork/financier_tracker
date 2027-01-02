//go:build integration

package integration_test

import (
	"context"
	"fmt"
	"math/big"
	"math/rand/v2"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	ratemodel "github.com/aykokindwork/financier_tracker/internal/features/rate/model"
	"github.com/aykokindwork/financier_tracker/internal/integration/rates"
	"github.com/aykokindwork/financier_tracker/internal/integration/ratesvc"
	"github.com/aykokindwork/financier_tracker/internal/integration/ratesvc/fakebank"
	"github.com/aykokindwork/financier_tracker/internal/platform/app/apperr"
	"github.com/aykokindwork/financier_tracker/internal/platform/testutil"
	"github.com/aykokindwork/financier_tracker/internal/platform/web/httpx"
)

// testRates это источник курсов, который тест может подменить. По умолчанию курсов нет.
type testRates struct{ rates.MonthSource }

func (r *testRates) Month(ctx context.Context, day time.Time) (ratemodel.RateTable, error) {
	if r.MonthSource == nil {
		return ratemodel.RateTable{}, apperr.ErrRateUnavailable
	}

	return r.MonthSource.Month(ctx, day)
}

type summaryResp struct {
	Month, From, To string
	Complete        bool
	Stale           bool
	Rate            string
	RateDate        string `json:"rate_date"`
	Totals          struct{ Income, Expense, Net int64 }
	Compare         struct {
		Rate     string
		RateDate string `json:"rate_date"`
		Totals   struct{ Income, Expense, Net int64 }
	}
	ByCurrency []struct {
		Currency            string
		Original, Converted struct{ Income, Expense, Net int64 }
	} `json:"by_currency"`
	Items []struct {
		CategoryID   int64 `json:"category_id"`
		Kind         string
		Total, Count int64
	}
	Unconverted []struct {
		Currency, Reason string
		Total            int64
	}
}

func (e *env) summary(t *testing.T, u user, query string) summaryResp {
	t.Helper()
	r := e.call(t, http.MethodGet, "/reports/summary?"+query, u.token, nil, nil)
	require.Equal(t, http.StatusOK, r.status, string(r.body))
	return decode[summaryResp](t, r.body)
}

func (e *env) spend(t *testing.T, u user, account int64, amount int64, at string) {
	t.Helper()
	require.NoError(t, e.db.Exec(`INSERT INTO transactions (user_id, account_id, category_id, kind, amount, occurred_at)
		SELECT user_id, id, ?, 'expense', ?, ? FROM accounts WHERE id = ?`, u.categoryID, amount, at, account).Error)
}

func (e *env) account(t *testing.T, u user, currency string) int64 {
	t.Helper()
	r := e.call(t, http.MethodPost, "/accounts", u.token, nil, map[string]any{"name": "in " + currency, "currency": currency})
	require.Equal(t, http.StatusCreated, r.status, string(r.body))
	return decode[struct{ ID int64 }](t, r.body).ID
}

// Курсы Нацбанка настоящие, остальные дни повторяют декабрьский.
func realRates(day time.Time) []fakebank.Rate {
	usd := "456.94"
	if day.Equal(time.Now().UTC().Truncate(24 * time.Hour)) {
		usd = "452.45"
	}

	return []fakebank.Rate{{Code: "USD", Value: usd, Quant: "1"}, {Code: "EUR", Value: "480.05", Quant: "1"}, {Code: "UZS", Value: "3.74", Quant: "100"}}
}

// startRates поднимает настоящий сервис rates с поддельным банком.
func startRates(t *testing.T, store *ratesvc.Store, bankURL string) string {
	t.Helper()
	loader := ratesvc.NewLoader(ratesvc.NewBank(bankURL), store)
	ctx, cancel := context.WithCancel(context.Background())
	var wg sync.WaitGroup
	wg.Go(func() { loader.Run(ctx) })
	engine := httpx.NewEngine()
	ratesvc.NewHandler(store, loader).Register(engine)
	srv := httptest.NewServer(engine)
	t.Cleanup(func() {
		srv.Close()
		cancel()
		wg.Wait()
	})
	return srv.URL
}

func fill(t *testing.T, store *ratesvc.Store, from, to time.Time) {
	t.Helper()
	bank := httptest.NewServer(fakebank.New(realRates))
	defer bank.Close()
	client := ratesvc.NewBank(bank.URL)
	for d := from; !d.After(to); d = d.AddDate(0, 0, 1) {
		day, err := client.Day(context.Background(), d)
		require.NoError(t, err)
		require.NoError(t, store.Save(context.Background(), d, day))
	}
}

func TestRates_Store(t *testing.T) {
	store := ratesvc.NewStore(testutil.OpenRatesTestDB(t))
	ctx := context.Background()
	d := func(day int) time.Time { return time.Date(2020, 12, day, 0, 0, 0, 0, time.UTC) }

	_, ok, err := store.Latest(ctx)
	require.NoError(t, err)
	require.False(t, ok)

	require.NoError(t, store.Save(ctx, d(2), ratesvc.DayRates{"USD": "456.94", "UZS": "0.0374"}))
	require.NoError(t, store.Save(ctx, d(2), ratesvc.DayRates{"USD": "1", "EUR": "480.05"})) // повтор прошлое не переписывает
	require.Error(t, store.Save(ctx, d(3), ratesvc.DayRates{"USD": "450", "EUR": "0"}))      // день записан весь или никак

	days, err := store.Days(ctx, d(1), d(3))
	require.NoError(t, err)
	require.Equal(t, map[string]ratesvc.DayRates{"2020-12-02": {"USD": "456.94", "UZS": "0.0374", "EUR": "480.05"}}, days)

	missing, err := store.Missing(ctx, d(1), d(4))
	require.NoError(t, err)
	require.Len(t, missing, 3)
	for i, want := range []time.Time{d(4), d(3), d(1)} {
		require.True(t, want.Equal(missing[i]), "%v", missing)
	}

	latest, ok, err := store.Latest(ctx)
	require.NoError(t, err)
	require.True(t, ok)
	require.True(t, d(2).Equal(latest))
}

// Весь путь: отчёт → кэш → HTTP → rates → своя база → банк.
func TestRates_Summary(t *testing.T) {
	e := newEnv(t)
	u := e.newUser(t, "summary@test.io")
	kzt, eur, uzs, odd := e.account(t, u, "KZT"), e.account(t, u, "EUR"), e.account(t, u, "UZS"), e.account(t, u, "ZZZ")
	e.spend(t, u, kzt, 10000000, "2020-12-01T10:00:00Z")
	e.spend(t, u, u.accountID, 10000, "2020-12-01T23:59:59Z")
	e.spend(t, u, u.accountID, 77, "2021-01-01T00:00:00Z") // уже другой месяц

	other := e.newUser(t, "stranger@test.io")
	e.spend(t, other, other.accountID, 999999, "2020-12-01T10:00:00Z")

	store := ratesvc.NewStore(testutil.OpenRatesTestDB(t))
	now := time.Now().UTC().Truncate(24 * time.Hour)
	fill(t, store, time.Date(2020, 11, 24, 0, 0, 0, 0, time.UTC), time.Date(2020, 12, 31, 0, 0, 0, 0, time.UTC))
	fill(t, store, now.AddDate(0, 0, -40), now)
	bank := fakebank.New(realRates)
	bank.Fail(0, http.StatusInternalServerError) // банк лежит, а загруженные даты отдаются
	bankSrv := httptest.NewServer(bank)
	defer bankSrv.Close()
	url := startRates(t, store, bankSrv.URL)
	e.rates.MonthSource = rates.NewCache(context.Background(), rates.New(url, 2*time.Second), time.Minute)

	got := e.summary(t, u, "month=2020-12&currency=kzt")
	require.True(t, got.Complete)
	require.False(t, got.Stale)
	require.Equal(t, "historical", got.Rate)
	require.EqualValues(t, 14569400, got.Totals.Expense)
	require.EqualValues(t, -14569400, got.Totals.Net)
	require.Equal(t, "current", got.Compare.Rate)
	require.Equal(t, now.Format("2006-01-02"), got.Compare.RateDate)
	require.EqualValues(t, 14524500, got.Compare.Totals.Expense)
	require.Len(t, got.Items, 1) // две валюты, одна категория, одна строка
	require.EqualValues(t, 2, got.Items[0].Count)
	require.NotNil(t, got.Unconverted)

	got = e.summary(t, u, "month=2020-12&currency=KZT&rate=current")
	require.EqualValues(t, 14524500, got.Totals.Expense)
	require.EqualValues(t, 14569400, got.Compare.Totals.Expense)

	got = e.summary(t, u, "month=2020-12&currency=USD")
	require.EqualValues(t, 31885, got.Totals.Expense) // 100 + 100000/456.94 = 318.85

	e.spend(t, u, eur, 10000, "2020-12-05T10:00:00Z")
	e.spend(t, u, uzs, 100000000, "2020-12-05T10:00:00Z")
	e.spend(t, u, odd, 500, "2020-12-05T10:00:00Z")
	got = e.summary(t, u, "month=2020-12&currency=KZT")
	require.False(t, got.Complete)
	require.EqualValues(t, 14569400+4800500+3740000, got.Totals.Expense)
	require.Equal(t, "ZZZ", got.Unconverted[0].Currency)
	require.Equal(t, "unknown_currency", got.Unconverted[0].Reason)
	require.EqualValues(t, 500, got.Unconverted[0].Total)

	got = e.summary(t, u, "month=2020-06&currency=KZT") // пустой месяц
	require.True(t, got.Complete)
	require.NotNil(t, got.Items)
	require.Empty(t, got.Items)
}

// Месяца в базе rates ещё нет: первый отчёт неполный, потом курсы догружаются.
func TestRates_LoadedOnDemand(t *testing.T) {
	e := newEnv(t)
	u := e.newUser(t, "demand@test.io")
	e.spend(t, u, u.accountID, 10000, "2000-01-03T10:00:00Z") // первый месяц: дней меньше всего
	gdb := testutil.OpenRatesTestDB(t)
	store := ratesvc.NewStore(gdb)
	bank := fakebank.New(realRates)
	bankSrv := httptest.NewServer(bank)
	defer bankSrv.Close()
	now := time.Now().UTC().Truncate(24 * time.Hour)
	fill(t, store, now.AddDate(0, 0, -366), now)
	fill(t, store, time.Date(2000, 1, 5, 0, 0, 0, 0, time.UTC), time.Date(2000, 1, 31, 0, 0, 0, 0, time.UTC))

	// ttl маленький, чтобы не ждать: неполный месяц живёт в кэше min(ttl, 10s)
	e.rates.MonthSource = rates.NewCache(context.Background(), rates.New(startRates(t, store, bankSrv.URL), 2*time.Second), 50*time.Millisecond)
	const q = "month=2000-01&currency=KZT"
	got := e.summary(t, u, q)
	require.False(t, got.Complete)
	require.Equal(t, "rate_unavailable", got.Unconverted[0].Reason)

	require.Eventually(t, func() bool { return e.summary(t, u, q).Complete }, 20*time.Second, 200*time.Millisecond)
	require.EqualValues(t, 4569400, e.summary(t, u, q).Totals.Expense)
	require.Eventually(t, func() bool { return len(bank.Asked()) == 4 }, 10*time.Second, 50*time.Millisecond)
	time.Sleep(time.Second)
	require.ElementsMatch(t, []string{"01.01.2000", "02.01.2000", "03.01.2000", "04.01.2000"}, bank.Asked()) // каждый день один раз
}

func TestRates_ServiceDown(t *testing.T) {
	e := newEnv(t)
	u := e.newUser(t, "down@test.io")
	e.spend(t, u, e.account(t, u, "KZT"), 300, "2020-12-01T10:00:00Z")
	e.spend(t, u, u.accountID, 100, "2020-12-01T10:00:00Z")
	got := e.summary(t, u, "month=2020-12&currency=KZT")
	require.False(t, got.Complete)
	require.EqualValues(t, 300, got.Totals.Expense)
	require.Equal(t, "rate_unavailable", got.Unconverted[0].Reason)

	for query, code := range map[string]string{
		"month=2020-12":                                            "invalid_currency",
		"month=2020-12&currency=KZTT":                              "invalid_currency",
		"month=2020-12&currency=KZT&rate=best":                     "invalid_rate_mode",
		"currency=KZT":                                             "period_required",
		"from=2020-12-01&currency=KZT":                             "period_required",
		"to=2020-12-01&currency=KZT":                               "period_required",
		"month=2020-12&from=2020-12-01&to=2020-12-31&currency=KZT": "period_required",
		"from=2020-12-02&to=2020-12-01&currency=KZT":               "invalid_period",
		"from=2020-12-32&to=2021-01-01&currency=KZT":               "invalid_day",
		"from=01.12.2020&to=31.12.2020&currency=KZT":               "invalid_day",
		"from=2020-01-01&to=2021-01-01&currency=KZT":               "period_too_long", // 367 дней
		"from=1900-01-01&to=2026-12-31&currency=KZT":               "period_too_long",
	} {
		r := e.call(t, http.MethodGet, "/reports/summary?"+query, u.token, nil, nil)
		require.Equal(t, http.StatusBadRequest, r.status, query)
		require.Equal(t, code, decode[errResp](t, r.body).Error.Code)
	}

	require.Equal(t, http.StatusUnauthorized, e.call(t, http.MethodGet, "/reports/summary?month=2020-12&currency=KZT", "", nil, nil).status)
}

// Курс свой на каждый день: перепутанный день или месяц сразу меняет сумму.
func dailyRates(day time.Time) []fakebank.Rate {
	n := day.Unix() / 86400
	return []fakebank.Rate{{Code: "USD", Value: fmt.Sprintf("%d.%02d", 400+n%151, n%97), Quant: "1"}}
}

// Год случайных операций на границах дней и месяцев. Итог за любой период сверяем с файлом экспорта:
// складываем и переводим его строки отдельно от кода отчёта.
func TestRates_PeriodMatchesExport(t *testing.T) {
	e := newEnv(t)
	u := e.newUser(t, "period@test.io")
	kzt := e.account(t, u, "KZT")
	times := []string{"00:00:00Z", "12:00:00Z", "23:59:59.999999Z"}
	first := time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC) // високосный год
	for i := range 600 {
		at := first.AddDate(0, 0, rand.N(366)).Format("2006-01-02") + "T" + times[i%3]
		e.spend(t, u, []int64{kzt, u.accountID}[i%2], 1+rand.N(int64(1_000_000)), at)
	}

	e.spend(t, u, kzt, 111, "2019-12-31T23:59:59.999999Z") // соседи года не входят
	e.spend(t, u, kzt, 222, "2021-01-01T00:00:00Z")

	store := ratesvc.NewStore(testutil.OpenRatesTestDB(t))
	now := time.Now().UTC().Truncate(24 * time.Hour)
	require.NoError(t, store.Save(context.Background(), now, ratesvc.DayRates{"USD": "500"}))
	for d := first.AddDate(0, 0, -7); d.Year() < 2021; d = d.AddDate(0, 0, 1) {
		require.NoError(t, store.Save(context.Background(), d, ratesvc.DayRates{"USD": dailyRates(d)[0].Value}))
	}

	bank := httptest.NewServer(fakebank.New(dailyRates))
	defer bank.Close()
	e.rates.MonthSource = rates.NewCache(context.Background(), rates.New(startRates(t, store, bank.URL), 2*time.Second), time.Minute)

	check := func(from, to string) summaryResp {
		got := e.summary(t, u, "currency=KZT&from="+from+"&to="+to)
		require.True(t, got.Complete)
		require.False(t, got.Stale)
		require.Equal(t, []string{from, to}, []string{got.From, got.To})
		exact, usd := new(big.Rat), int64(0)
		for _, row := range e.export(t, u.token, "?from="+from+"&to="+to) {
			value := new(big.Rat).SetInt64(cents(row[5]))
			if row[2] == "USD" {
				usd += cents(row[5])
				day, err := time.Parse("2006-01-02", row[0])
				require.NoError(t, err)
				rate, ok := new(big.Rat).SetString(dailyRates(day)[0].Value)
				require.True(t, ok)
				value.Mul(value, rate)
			}

			exact.Add(exact, value)
		}

		want, _ := strconv.ParseInt(exact.FloatString(0), 10, 64)
		require.Equal(t, want, got.Totals.Expense, "%s %s", from, to)
		for _, c := range got.ByCurrency {
			if c.Currency == "USD" {
				require.Equal(t, usd, c.Original.Expense)
			}
		}

		return got
	}

	year := check("2020-01-01", "2020-12-31")
	require.EqualValues(t, 600, year.Items[0].Count)
	var months int64
	for m := range 12 {
		start := first.AddDate(0, m, 0)
		from, to := start.Format("2006-01-02"), start.AddDate(0, 1, -1).Format("2006-01-02")
		got := check(from, to)
		months += got.Totals.Expense
		old := e.summary(t, u, "currency=KZT&month="+start.Format("2006-01")) // прежний адрес даёт то же самое
		require.Equal(t, start.Format("2006-01"), old.Month)
		old.Month = ""
		require.Equal(t, got, old)
	}

	require.InDelta(t, year.Totals.Expense, months, 12) // каждый месяц округлён отдельно
	for range 30 {
		from := first.AddDate(0, 0, rand.N(366))
		check(from.Format("2006-01-02"), from.AddDate(0, 0, rand.N(367-from.YearDay())).Format("2006-01-02"))
	}
}

func (e *env) exportIn(t *testing.T, u user, currency, query string) [][]string {
	t.Helper()
	r := e.call(t, "GET", "/transactions/export?currency="+currency+"&"+query, u.token, nil, nil)
	require.Equal(t, http.StatusOK, r.status, string(r.body))
	rows, err := parseExportAs(r, exportHeader+";rate;rate_date;amount_"+strings.ToUpper(currency))
	require.NoError(t, err)
	return rows
}

// fixedRates отдаёт одни и те же таблицы, месяцев без таблицы нет.
type fixedRates map[string]ratemodel.RateTable

func (f fixedRates) Month(_ context.Context, day time.Time) (ratemodel.RateTable, error) {
	table, ok := f[day.Format("2006-01")]
	if !ok {
		return table, apperr.ErrRateUnavailable
	}

	return table, nil
}

func rateTable(t *testing.T, days map[string]map[string]string) ratemodel.RateTable {
	t.Helper()
	table := ratemodel.RateTable{Base: "KZT", Days: map[string]map[string]*big.Rat{}, Complete: true}
	for day, rates := range days {
		table.Days[day] = map[string]*big.Rat{}
		for code, v := range rates {
			value, ok := new(big.Rat).SetString(v)
			require.True(t, ok)
			table.Days[day][code] = value
		}
	}

	return table
}

func TestRates_ExportColumns(t *testing.T) {
	e := newEnv(t)
	u := e.newUser(t, "columns@test.io") // основной счёт в USD
	kzt, uzs, odd, savings := e.account(t, u, "KZT"), e.account(t, u, "UZS"), e.account(t, u, "ZZZ"), e.secondAccount(t, u, "USD")
	now := time.Now().UTC()
	today := now.Format("2006-01-02")
	e.rates.MonthSource = fixedRates{
		"2020-12":             rateTable(t, map[string]map[string]string{"2020-12-10": {"USD": "510.25", "UZS": "0.0374"}}),
		now.Format("2006-01"): rateTable(t, map[string]map[string]string{today: {"USD": "450"}}),
	}
	e.spend(t, u, kzt, 10000, "2020-12-10T00:00:00Z")
	e.spend(t, u, u.accountID, 333, "2020-12-10T23:59:59Z")
	e.spend(t, u, u.accountID, 100, "2020-12-12T10:00:00Z") // курса на день нет, берём за 10-е
	e.spend(t, u, uzs, 100000000, "2020-12-13T10:00:00Z")
	e.spend(t, u, odd, 500, "2020-12-14T10:00:00Z")         // такой валюты в курсах нет
	e.spend(t, u, u.accountID, 200, "2020-12-25T10:00:00Z") // курс слишком старый
	require.NoError(t, e.db.Exec(`INSERT INTO transactions (user_id, account_id, category_id, kind, amount, occurred_at, transfer_account_id)
		SELECT user_id, id, ?, 'income', 1000, '2020-12-15T10:00:00Z', ? FROM accounts WHERE id = ?`, u.categoryID, savings, u.accountID).Error)

	tail := func(rows [][]string) (out [][]string) {
		for _, r := range rows {
			out = append(out, append([]string{r[2], r[3], r[5]}, r[8:]...))
		}
		return out
	}
	const december = "from=2020-12-01&to=2020-12-31"
	require.Equal(t, [][]string{
		{"KZT", "expense", "100,00", "1", "", "100,00"},
		{"USD", "expense", "3,33", "510,25", "2020-12-10", "1699,13"}, // 1699.1325
		{"USD", "expense", "1,00", "510,25", "2020-12-10", "510,25"},
		{"UZS", "expense", "1000000,00", "0,0374", "2020-12-10", "37400,00"},
		{"ZZZ", "expense", "5,00", "", "", ""},
		{"USD", "transfer", "10,00", "510,25", "2020-12-10", "5102,50"},
		{"USD", "expense", "2,00", "", "", ""},
	}, tail(e.exportIn(t, u, "kzt", december)))

	got := tail(e.exportIn(t, u, "USD", december))
	require.Equal(t, []string{"KZT", "expense", "100,00", "0,001959823616", "2020-12-10", "0,20"}, got[0])
	require.Equal(t, []string{"USD", "expense", "3,33", "1", "", "3,33"}, got[1])

	// Будущая операция: последний известный курс, и его дата видна.
	future := now.AddDate(0, 0, 40)
	e.spend(t, u, u.accountID, 200, future.Format(time.RFC3339))
	day := future.Format("2006-01-02")
	require.Equal(t, [][]string{{"USD", "expense", "2,00", "450", today, "900,00"}}, tail(e.exportIn(t, u, "KZT", "from="+day+"&to="+day)))

	// Без currency файл прежний.
	require.Len(t, e.export(t, u.token, "?"+december), 7)

	for query, code := range map[string]string{
		"currency=KZT":                                "period_required",
		"currency=KZT&from=2020-12-01":                "period_required",
		"currency=KZT&from=2020-01-01&to=2021-01-01":  "period_too_long",
		"currency=KZT&from=2020-12-02&to=2020-12-01":  "invalid_period",
		"currency=tenge&from=2020-12-01&to=2020-12-2": "invalid_day",
		"currency=tenge&" + december:                  "invalid_currency",
		"currency==1%2B1&" + december:                 "invalid_currency", // код попадает в заголовок файла
	} {
		r := e.call(t, "GET", "/transactions/export?"+query, u.token, nil, nil)
		e.requireCode(t, r, http.StatusBadRequest, code)
	}
}

// hungRates зависает, пока запрос не отменят.
type hungRates struct{ waiting chan struct{} }

func (h hungRates) Month(ctx context.Context, _ time.Time) (ratemodel.RateTable, error) {
	h.waiting <- struct{}{}
	<-ctx.Done()
	return ratemodel.RateTable{}, ctx.Err()
}

// Сервис курсов завис у десяти человек сразу. Обычный экспорт остальных этого не замечает,
// а эти десять получают файл без курсов.
func TestRates_ExportHungService(t *testing.T) {
	e := newEnv(t)
	hung := hungRates{make(chan struct{}, 100)}
	e.rates.MonthSource = hung
	users := make([]user, 11)
	for i := range users {
		users[i] = e.newUser(t, fmt.Sprintf("hung%d@test.io", i))
		e.spend(t, users[i], users[i].accountID, 100, "2020-12-10T10:00:00Z")
	}

	var wg sync.WaitGroup
	got := make([]resp, 10)
	errs := make([]error, 10)
	for i := range got {
		wg.Go(func() {
			got[i], errs[i] = e.doRequest("GET", "/transactions/export?currency=KZT&from=2020-12-01&to=2020-12-31", users[i].token, nil, nil)
		})
	}

	for range 20 { // у каждого два месяца: декабрь и текущий
		<-hung.waiting
	}

	start := time.Now()
	require.Len(t, e.export(t, users[10].token, ""), 1)
	require.Less(t, time.Since(start), 3*time.Second)
	wg.Wait()
	for i, r := range got {
		require.NoError(t, errs[i])
		rows, err := parseExportAs(r, exportHeader+";rate;rate_date;amount_KZT")
		require.NoError(t, err)
		require.Equal(t, []string{"", "", ""}, rows[0][8:])
	}
}
