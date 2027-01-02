//go:build integration

package integration_test

import (
	"fmt"
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"

	transactionmodel "github.com/aykokindwork/financier_tracker/internal/features/transaction/model"
	transactionschema "github.com/aykokindwork/financier_tracker/internal/features/transaction/schema"
	"github.com/aykokindwork/financier_tracker/internal/platform/testutil"
)

func (e *env) create(t *testing.T, u user, key string, amount int64) int64 {
	t.Helper()
	r := e.call(t, "POST", "/transactions", u.token, idem(key), txBody(u, amount))
	require.Equal(t, http.StatusCreated, r.status, string(r.body))
	return decode[txResp](t, r.body).ID
}

func (e *env) patch(token string, id int64, body map[string]any) (resp, error) {
	return e.doRequest("PATCH", fmt.Sprintf("/transactions/%d", id), token, nil, body)
}

func (e *env) edit(t *testing.T, token string, id int64, body map[string]any) transactionschema.TransactionResponse {
	t.Helper()
	r, err := e.patch(token, id, body)
	require.NoError(t, err)
	require.Equal(t, http.StatusOK, r.status, string(r.body))
	return decode[transactionschema.TransactionResponse](t, r.body)
}

func (e *env) remove(token string, id int64) (resp, error) {
	return e.doRequest("DELETE", fmt.Sprintf("/transactions/%d", id), token, nil, nil)
}

func (e *env) removeOK(t *testing.T, token string, id int64) {
	t.Helper()
	r, err := e.remove(token, id)
	require.NoError(t, err)
	require.Equal(t, http.StatusNoContent, r.status, string(r.body))
	require.Empty(t, r.body)
}

func (e *env) monthly(t *testing.T, token, month string) string {
	t.Helper()
	r := e.call(t, "GET", "/reports/monthly?month="+month, token, nil, nil)
	require.Equal(t, http.StatusOK, r.status, string(r.body))
	return string(r.body)
}

func TestEditDB_TotalsFollow(t *testing.T) {
	for _, newestFirst := range []bool{false, true} { // события могут прийти и не по порядку
		t.Run(fmt.Sprint("newestFirst=", newestFirst), func(t *testing.T) {
			e := newEnv(t)
			u := e.newUser(t, "anya@test.io")
			home := e.newCategory(t, u.token, "Дом", "expense")
			coffee, moved, extra := e.create(t, u, "1", 1500000), e.create(t, u, "2", 700), e.create(t, u, "3", 90)

			got := e.edit(t, u.token, coffee, map[string]any{"amount": 150000})
			require.Equal(t, int64(150000), got.Amount)
			require.Equal(t, "milk", got.Description) // остальное не тронули
			require.Equal(t, u.categoryID, got.CategoryID)

			// Всё сразу и в другой месяц. Время Postgres округлил бы до января.
			got = e.edit(t, u.token, moved, map[string]any{
				"amount": 800, "category_id": home, "description": "", "occurred_at": "2026-11-30T23:59:59.9999999Z"})
			require.Empty(t, got.Description)
			require.Equal(t, home, got.CategoryID)

			dateOnly := e.create(t, u, "4", 33)
			e.edit(t, u.token, dateOnly, map[string]any{"occurred_at": "2026-10-31T10:00:00Z"})

			events := e.countEvents(t)
			e.edit(t, u.token, coffee, map[string]any{"amount": 150000, "description": "кофе"}) // сумма та же
			require.Equal(t, events, e.countEvents(t))

			e.removeOK(t, u.token, extra)
			e.checkTotals(t, newestFirst)
			require.Contains(t, e.monthly(t, u.token, "2026-12"), `"total":150000`)
			require.Contains(t, e.monthly(t, u.token, "2026-11"), `"total":800`)
			require.Contains(t, e.monthly(t, u.token, "2026-10"), `"total":33`)
		})
	}
}

func TestDeleteDB_HiddenEverywhere(t *testing.T) {
	e := newEnv(t)
	u := e.newUser(t, "anya@test.io")
	id := e.create(t, u, "k", 500)
	e.removeOK(t, u.token, id)
	e.checkTotals(t, true) // «удалена» раньше, чем «создана»

	for _, path := range []string{"/transactions", "/reports/categories", "/reports/monthly?month=2026-12"} {
		r := e.call(t, "GET", path, u.token, nil, nil)
		require.JSONEq(t, "[]", string(r.body), path)
	}

	require.Empty(t, e.summary(t, u, "month=2026-12&currency=USD").Items)
	require.Equal(t, http.StatusNotFound, e.call(t, "GET", fmt.Sprintf("/transactions/%d", id), u.token, nil, nil).status)
	r, err := e.patch(u.token, id, map[string]any{"amount": 1})
	require.NoError(t, err)
	require.Equal(t, http.StatusNotFound, r.status)
	r, err = e.remove(u.token, id)
	require.NoError(t, err)
	require.Equal(t, http.StatusNotFound, r.status)

	// Повтор старого запроса новую операцию не создаёт.
	r = e.call(t, "POST", "/transactions", u.token, idem("k"), txBody(u, 500))
	require.Equal(t, http.StatusCreated, r.status, string(r.body))
	require.Equal(t, "true", r.header.Get("Idempotent-Replayed"))
	require.Zero(t, e.countTx(t))
	require.Equal(t, int64(2), e.countEvents(t))
}

func TestEditDB_SameStatementAgain(t *testing.T) {
	k := newKaspiEnv(t)
	rows := []testutil.KaspiRow{kaspiShop, kaspiRide, kaspiSalary}
	k.save(t, 3, 0, rows...)
	shop := k.txID(t, kaspiShop.Details)
	k.edit(t, k.token, shop, map[string]any{"amount": 777, "description": "подарок", "occurred_at": "2026-10-05T00:00:00Z"})
	k.removeOK(t, k.token, k.txID(t, kaspiRide.Details))

	k.save(t, 0, 3, rows...)
	require.Equal(t, int64(2), k.countTx(t))
	var amount int64
	require.NoError(t, k.db.Raw("SELECT amount FROM transactions WHERE id = ?", shop).Scan(&amount).Error)
	require.Equal(t, int64(777), amount)
	k.checkTotals(t, false)
}

func TestEditDB_SameCSVAgain(t *testing.T) {
	e := newEnv(t)
	u := e.newUser(t, "anya@test.io")
	file := csvOf(importRows(3))
	require.Equal(t, 3, e.importOK(t, u.token, "imp", file).Imported)
	var ids []int64
	require.NoError(t, e.db.Model(&transactionmodel.Transaction{}).Order("id").Pluck("id", &ids).Error)
	e.edit(t, u.token, ids[0], map[string]any{"amount": 777})
	e.removeOK(t, u.token, ids[1])

	again := e.importOK(t, u.token, "imp", file)
	require.Equal(t, 3, again.Duplicates)
	require.Zero(t, again.Imported+again.Failed)
	require.Equal(t, int64(2), e.countTx(t))
}

func TestDeleteDB_Concurrent(t *testing.T) {
	e := newEnv(t)
	u := e.newUser(t, "anya@test.io")
	id := e.create(t, u, "k", 500)
	results, errs := runConcurrently(20, func(int) (resp, error) { return e.remove(u.token, id) })
	count := map[int]int{}
	for i, r := range results {
		require.NoError(t, errs[i])
		count[r.status]++
	}

	require.Equal(t, map[int]int{http.StatusNoContent: 1, http.StatusNotFound: 19}, count)
	require.Equal(t, int64(2), e.countEvents(t))
	e.checkTotals(t, false)
}

func TestEditDB_ConcurrentWithDelete(t *testing.T) {
	e := newEnv(t)
	u := e.newUser(t, "anya@test.io")
	for round := range 10 {
		id := e.create(t, u, fmt.Sprint(round), 500)
		results, errs := runConcurrently(12, func(i int) (resp, error) {
			if i == 6 {
				return e.remove(u.token, id)
			}

			return e.patch(u.token, id, map[string]any{"amount": 100 + i})
		})
		for i, r := range results {
			require.NoError(t, errs[i])
			require.Contains(t, []int{http.StatusOK, http.StatusNoContent, http.StatusNotFound}, r.status, string(r.body))
		}
	}

	require.Zero(t, e.countTx(t))
	e.checkTotals(t, false)
	require.JSONEq(t, "[]", e.monthly(t, u.token, "2026-12"))
}

func TestEditDB_Rejected(t *testing.T) {
	e := newEnv(t)
	u, stranger := e.newUser(t, "anya@test.io"), e.newUser(t, "stranger@test.io")
	id := e.create(t, u, "k", 500)
	for name, tc := range map[string]struct {
		token  string
		body   map[string]any
		status int
		code   string
	}{
		"empty":                     {u.token, map[string]any{}, 400, "nothing_to_update"},
		"account cannot be changed": {u.token, map[string]any{"account_id": u.accountID}, 400, "nothing_to_update"},
		"zero amount":               {u.token, map[string]any{"amount": 0}, 400, "invalid_amount"},
		"zero category":             {u.token, map[string]any{"category_id": 0}, 400, "invalid_request"},
		"remember alone":            {u.token, map[string]any{"amount": 5, "remember": true}, 400, "remember_without_category"},
		"foreign transaction":       {stranger.token, map[string]any{"amount": 5}, 404, "not_found"},
	} {
		t.Run(name, func(t *testing.T) {
			r, err := e.patch(tc.token, id, tc.body)
			require.NoError(t, err)
			require.Equal(t, tc.status, r.status, string(r.body))
			require.Equal(t, tc.code, decode[errResp](t, r.body).Error.Code)
		})
	}

	r, err := e.remove(stranger.token, id)
	require.NoError(t, err)
	require.Equal(t, http.StatusNotFound, r.status)
	require.Equal(t, int64(1), e.countEvents(t))
	require.Equal(t, int64(1), e.countTx(t))
}

// Событие не записалось: операция остаётся на месте.
func TestDeleteDB_Atomic(t *testing.T) {
	e := newEnv(t)
	u := e.newUser(t, "anya@test.io")
	id := e.create(t, u, "k", 500)
	require.NoError(t, e.db.Exec("ALTER TABLE outbox_events ADD CONSTRAINT boom CHECK (false) NOT VALID").Error)
	t.Cleanup(func() { e.db.Exec("ALTER TABLE outbox_events DROP CONSTRAINT boom") })

	r, err := e.remove(u.token, id)
	require.NoError(t, err)
	require.Equal(t, http.StatusInternalServerError, r.status)
	require.Equal(t, int64(1), e.countTx(t))
}
