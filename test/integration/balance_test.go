//go:build integration

package integration_test

import (
	"fmt"
	"net/http"
	"strconv"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	accountschema "github.com/aykokindwork/financier_tracker/internal/features/account/schema"
)

func (e *env) getAccount(t *testing.T, token string, id int64) accountschema.AccountResponse {
	t.Helper()
	r := e.call(t, "GET", fmt.Sprintf("/accounts/%d", id), token, nil, nil)
	require.Equal(t, http.StatusOK, r.status, string(r.body))
	return decode[accountschema.AccountResponse](t, r.body)
}

func (e *env) setOpening(t *testing.T, token string, id int64, amount any, date string) resp {
	t.Helper()
	return e.call(t, "PUT", fmt.Sprintf("/accounts/%d/opening", id), token, nil, map[string]any{"amount": amount, "date": date})
}

func (e *env) addAt(t *testing.T, u user, category, amount int64, at string) int64 {
	t.Helper()
	body := txBody(u, amount)
	body["category_id"], body["occurred_at"] = category, at
	r := e.call(t, "POST", "/transactions", u.token, idem(fmt.Sprint(category, amount, at)), body)
	require.Equal(t, http.StatusCreated, r.status, string(r.body))
	return decode[txResp](t, r.body).ID
}

func TestBalanceDB_FromOpening(t *testing.T) {
	e := newEnv(t)
	u := e.newUser(t, "anya@test.io")
	salary := e.newCategory(t, u.token, "Зарплата", "income")
	check := func(want int64) {
		t.Helper()
		require.Equal(t, want, e.getAccount(t, u.token, u.accountID).Balance)
	}

	check(0)
	require.Nil(t, e.getAccount(t, u.token, u.accountID).Opening)
	e.addAt(t, u, u.categoryID, 1000, "2025-11-30T23:59:59.999999Z") // последний миг дня отсчёта
	coffee := e.addAt(t, u, u.categoryID, 300, "2025-12-01T00:00:00Z")
	e.addAt(t, u, salary, 5000, "2025-12-05T10:00:00Z")
	check(-1000 - 300 + 5000) // точки отсчёта нет: с нуля и по всем операциям

	r := e.setOpening(t, u.token, u.accountID, 100000, "2025-11-30")
	require.Equal(t, http.StatusOK, r.status, string(r.body))
	got := decode[accountschema.AccountResponse](t, r.body)
	require.Equal(t, int64(100000-300+5000), got.Balance)
	require.Equal(t, &accountschema.OpeningResponse{Amount: 100000, Date: "2025-11-30", Source: "manual"}, got.Opening)

	e.addAt(t, u, u.categoryID, 777, "2025-10-01T00:00:00Z") // старая операция уже учтена в точке отсчёта
	check(104700)
	e.edit(t, u.token, coffee, map[string]any{"amount": 200})
	check(104800)
	e.removeOK(t, u.token, coffee)
	check(105000)

	now := time.Now().UTC()
	e.addAt(t, u, u.categoryID, 50, now.Format(time.RFC3339))
	check(104950)
	e.addAt(t, u, u.categoryID, 60, now.AddDate(0, 0, 2).Format(time.RFC3339)) // будущее ещё не потрачено
	check(104950)

	for _, amount := range []int64{0, -500} { // ноль и овердрафт
		require.Equal(t, http.StatusOK, e.setOpening(t, u.token, u.accountID, amount, "2025-11-30").status)
		check(amount + 5000 - 50)
	}
}

func TestBalanceDB_AccountsAreSeparate(t *testing.T) {
	e := newEnv(t)
	u, stranger := e.newUser(t, "anya@test.io"), e.newUser(t, "stranger@test.io")
	second := e.account(t, u, "KZT")
	e.addAt(t, u, u.categoryID, 300, "2025-12-01T00:00:00Z")
	require.Equal(t, http.StatusOK, e.setOpening(t, u.token, second, 900, "2025-12-31").status)

	r := e.call(t, "GET", "/accounts", u.token, nil, nil)
	list := decode[[]accountschema.AccountResponse](t, r.body)
	require.Len(t, list, 2)
	require.Equal(t, []int64{-300, 900}, []int64{list[0].Balance, list[1].Balance})
	require.Nil(t, list[0].Opening)

	require.Equal(t, http.StatusNotFound, e.setOpening(t, stranger.token, second, 1, "2025-12-31").status)
	require.Equal(t, http.StatusNotFound, e.call(t, "GET", fmt.Sprintf("/accounts/%d", second), stranger.token, nil, nil).status)
	require.Equal(t, int64(900), e.getAccount(t, u.token, second).Balance)
}

func TestBalanceDB_OpeningRejected(t *testing.T) {
	e := newEnv(t)
	u := e.newUser(t, "anya@test.io")
	today := time.Now().UTC()
	for name, tc := range map[string]struct {
		amount any
		date   string
		code   string
	}{
		"today is not over": {1, today.Format("2006-01-02"), "invalid_opening_date"},
		"future":            {1, today.AddDate(0, 1, 0).Format("2006-01-02"), "invalid_opening_date"},
		"no amount":         {nil, "2025-12-01", "invalid_request"},
		"bad date":          {1, "2025-02-30", "invalid_request"},
		"no date":           {1, "", "invalid_request"},
	} {
		t.Run(name, func(t *testing.T) {
			r := e.setOpening(t, u.token, u.accountID, tc.amount, tc.date)
			require.Equal(t, http.StatusBadRequest, r.status, string(r.body))
			require.Equal(t, tc.code, decode[errResp](t, r.body).Error.Code)
		})
	}

	require.Nil(t, e.getAccount(t, u.token, u.accountID).Opening)
	require.Equal(t, http.StatusOK, e.setOpening(t, u.token, u.accountID, 1, today.AddDate(0, 0, -1).Format("2006-01-02")).status)
}

// Выписка начинается 30.11, точка отсчёта на день раньше. Вместе с операциями выписки она даёт остаток в конце. Повторная загрузка баланс не меняет.
func TestBalanceDB_KaspiStatement(t *testing.T) {
	k := newKaspiEnv(t)
	id, err := strconv.ParseInt(k.account, 10, 64)
	require.NoError(t, err)
	require.Equal(t, http.StatusOK, k.setOpening(t, k.token, id, 100000, "2026-11-29").status)
	k.save(t, 3, 0, kaspiShop, kaspiRide, kaspiSalary)
	want := 100000 + k.sum(t)
	require.Equal(t, want, k.getAccount(t, k.token, id).Balance)
	k.save(t, 0, 3, kaspiShop, kaspiRide, kaspiSalary)
	require.Equal(t, want, k.getAccount(t, k.token, id).Balance)
}
