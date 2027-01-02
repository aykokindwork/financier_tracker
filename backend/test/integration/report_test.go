//go:build integration

package integration_test

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"

	reportschema "github.com/aykokindwork/financier_tracker/internal/features/report/schema"
	transactionschema "github.com/aykokindwork/financier_tracker/internal/features/transaction/schema"
)

func TestReportDB_ByCategoryAndCurrency(t *testing.T) {
	e := newEnv(t)
	a := e.newUser(t, "a@b.com") // счёт Card в USD
	b := e.newUser(t, "b@b.com")

	r := e.call(t, "POST", "/accounts", a.token, nil, map[string]any{
		"name":     "Kaspi",
		"currency": "KZT",
	})
	require.Equal(t, http.StatusCreated, r.status, string(r.body))
	kzt := a
	kzt.accountID = decode[txResp](t, r.body).ID

	add := func(u user, key string, amount int64) {
		r := e.call(t, "POST", "/transactions", u.token, idem(key), txBody(u, amount))
		require.Equal(t, http.StatusCreated, r.status, string(r.body))
	}
	add(a, "1", 100)
	add(a, "2", 250)
	add(kzt, "3", 5000)
	add(b, "4", 999)

	r = e.call(t, "GET", "/reports/categories", a.token, nil, nil)
	require.Equal(t, http.StatusOK, r.status, string(r.body))
	totals := map[string]int64{}
	rows := decode[[]reportschema.CategoryTotalResponse](t, r.body)
	for _, row := range rows {
		totals[row.Currency] = row.Total
	}

	require.Len(t, rows, 2)
	require.Equal(t, map[string]int64{
		"USD": 350,
		"KZT": 5000,
	}, totals)

	r = e.call(t, "GET", "/reports/categories?from=2027-01-01T00:00:00Z", a.token, nil, nil)
	require.JSONEq(t, `[]`, string(r.body))
}

// Операции на самых краях месяца: история, отчёт и экспорт за одни и те же дни должны сойтись.
func TestPeriod_Days(t *testing.T) {
	e := newEnv(t)
	u := e.newUser(t, "days@test.io")
	for at, amount := range map[string]int64{
		"2026-11-30T23:59:59.999999Z": 1, // до периода
		"2026-12-01T00:00:00Z":        10,
		"2026-12-31T00:00:00Z":        100,
		"2026-12-31T23:59:59.999999Z": 1000,
		"2027-01-01T00:00:00Z":        10000, // после
	} {
		body := txBody(u, amount)
		body["occurred_at"] = at
		require.Equal(t, http.StatusCreated, e.call(t, "POST", "/transactions", u.token, idem(at), body).status)
	}

	for period, want := range map[string]int64{
		"from=2026-12-01&to=2026-12-31": 1110,
		"from=2026-12-31&to=2026-12-31": 1100,
		"from=2026-12-31":               11100,
		"to=2026-12-31":                 1111,
		"from=&to=":                     11111,
		"from=2026-12-01T00:00:00Z&to=2026-12-31T00:00:00Z":             110, // точное время работает как раньше
		"from=2026-12-01T05:00:00%2B05:00&to=2026-12-31T23:59:59.9999Z": 110,
	} {
		t.Run(period, func(t *testing.T) {
			r := e.call(t, "GET", "/transactions?"+period, u.token, nil, nil)
			require.Equal(t, http.StatusOK, r.status, string(r.body))
			var history int64
			for _, tx := range decode[[]transactionschema.TransactionResponse](t, r.body) {
				history += tx.Amount
			}
			require.Equal(t, want, history)

			r = e.call(t, "GET", "/reports/categories?"+period, u.token, nil, nil)
			require.Equal(t, http.StatusOK, r.status, string(r.body))
			rows := decode[[]reportschema.CategoryTotalResponse](t, r.body)
			require.Len(t, rows, 1)
			require.Equal(t, want, rows[0].Total)
		})
	}

	require.Len(t, e.export(t, u.token, "?from=2026-12-01&to=2026-12-31"), 3)
	for _, path := range []string{"/transactions", "/reports/categories"} {
		e.requireCode(t, e.call(t, "GET", path+"?to=2026-02-30", u.token, nil, nil), http.StatusBadRequest, "invalid_request")
		e.requireCode(t, e.call(t, "GET", path+"?from=2026-12-02&to=2026-12-01", u.token, nil, nil), http.StatusBadRequest, "invalid_period")
	}
}
