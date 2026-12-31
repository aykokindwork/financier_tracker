//go:build integration

package integration_test

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"

	reportschema "github.com/aykokindwork/financier_tracker/internal/features/report/schema"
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
