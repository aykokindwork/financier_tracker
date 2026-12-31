//go:build integration

package integration_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	ratemodel "github.com/aykokindwork/financier_tracker/internal/features/rate/model"
	reportservice "github.com/aykokindwork/financier_tracker/internal/features/report/service"
	"github.com/aykokindwork/financier_tracker/internal/integration/rates"
	"github.com/aykokindwork/financier_tracker/internal/integration/ratesvc"
	"github.com/aykokindwork/financier_tracker/internal/integration/ratesvc/fakebank"
	"github.com/aykokindwork/financier_tracker/internal/platform/app/apperr"
	"github.com/aykokindwork/financier_tracker/internal/platform/testutil"
	"github.com/aykokindwork/financier_tracker/internal/platform/web/httpx"
)

// testRates это источник курсов, который тест может подменить. По умолчанию курсов нет.
type testRates struct{ reportservice.MonthRates }

func (r *testRates) Month(ctx context.Context, day time.Time) (ratemodel.RateTable, error) {
	if r.MonthRates == nil {
		return ratemodel.RateTable{}, apperr.ErrRateUnavailable
	}

	return r.MonthRates.Month(ctx, day)
}

type summaryResp struct {
	Complete bool
	Stale    bool
	Rate     string
	RateDate string `json:"rate_date"`
	Totals   struct{ Income, Expense, Net int64 }
	Compare  struct {
		Rate     string
		RateDate string `json:"rate_date"`
		Totals   struct{ Income, Expense, Net int64 }
	}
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
	e.rates.MonthRates = rates.NewCache(context.Background(), rates.New(url, 2*time.Second), time.Minute)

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
	e.rates.MonthRates = rates.NewCache(context.Background(), rates.New(startRates(t, store, bankSrv.URL), 2*time.Second), 50*time.Millisecond)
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
		"month=2020-12":                        "invalid_currency",
		"month=2020-12&currency=KZTT":          "invalid_currency",
		"month=2020-12&currency=KZT&rate=best": "invalid_rate_mode",
	} {
		r := e.call(t, http.MethodGet, "/reports/summary?"+query, u.token, nil, nil)
		require.Equal(t, http.StatusBadRequest, r.status, query)
		require.Equal(t, code, decode[errResp](t, r.body).Error.Code)
	}

	require.Equal(t, http.StatusUnauthorized, e.call(t, http.MethodGet, "/reports/summary?month=2020-12&currency=KZT", "", nil, nil).status)
}
