//go:build integration

package integration_test

import (
	"fmt"
	"net/http"
	"strconv"
	"testing"

	"github.com/stretchr/testify/require"

	transactionschema "github.com/aykokindwork/financier_tracker/internal/features/transaction/schema"
)

func transferBody(from, to, amount int64) map[string]any {
	return map[string]any{"from_account_id": from, "to_account_id": to, "amount": amount, "occurred_at": "2026-12-20T10:00:00Z"}
}

func (e *env) transfer(t *testing.T, u user, key string, from, to, amount int64) int64 {
	t.Helper()
	r := e.call(t, "POST", "/transfers", u.token, idem(key), transferBody(from, to, amount))
	require.Equal(t, http.StatusCreated, r.status, string(r.body))
	got := decode[transactionschema.TransactionResponse](t, r.body)
	require.Equal(t, &to, got.TransferAccountID)
	return got.ID
}

func (e *env) requireBalances(t *testing.T, u user, want map[int64]int64) {
	t.Helper()
	for id, balance := range want {
		require.Equal(t, balance, e.getAccount(t, u.token, id).Balance, "account %d", id)
	}
}

func (e *env) secondAccount(t *testing.T, u user, currency string) int64 {
	t.Helper()
	r := e.call(t, "POST", "/accounts", u.token, nil, map[string]any{"name": "Депозит " + currency, "currency": currency})
	require.Equal(t, http.StatusCreated, r.status, string(r.body))
	return decode[txResp](t, r.body).ID
}

func TestTransferDB_MovesMoneyNotReports(t *testing.T) {
	e := newEnv(t)
	u := e.newUser(t, "anya@test.io")
	card, deposit := u.accountID, e.secondAccount(t, u, "USD")
	require.Equal(t, http.StatusOK, e.setOpening(t, u.token, card, 1000, "2026-11-30").status)
	e.create(t, u, "milk", 30)
	reports := func() (out []string) {
		for _, path := range []string{"/reports/categories", "/reports/monthly?month=2026-12", "/reports/summary?month=2026-12&currency=USD"} {
			out = append(out, string(e.call(t, "GET", path, u.token, nil, nil).body))
		}
		return out
	}
	e.checkTotals(t, false)
	before := reports()

	id := e.transfer(t, u, "t", card, deposit, 500)
	e.requireBalances(t, u, map[int64]int64{card: 470, deposit: 500})
	require.Equal(t, id, e.transfer(t, u, "t", card, deposit, 500)) // повтор запроса
	r := e.call(t, "POST", "/transfers", u.token, idem("t"), transferBody(deposit, card, 500))
	require.Equal(t, http.StatusConflict, r.status) // тот же ключ, другое направление

	e.edit(t, u.token, id, map[string]any{"amount": 600})
	e.requireBalances(t, u, map[int64]int64{card: 370, deposit: 600})

	for account, want := range map[int64]int{card: 2, deposit: 1} { // перевод виден в истории обоих счетов
		r := e.call(t, "GET", fmt.Sprintf("/transactions?account_id=%d", account), u.token, nil, nil)
		require.Len(t, decode[[]transactionschema.TransactionResponse](t, r.body), want)
	}

	require.Equal(t, int64(1), e.countEvents(t)) // только молоко
	e.checkTotals(t, false)
	require.Equal(t, before, reports())

	e.removeOK(t, u.token, id)
	e.requireBalances(t, u, map[int64]int64{card: 970, deposit: 0})
	e.checkTotals(t, false)
}

func TestTransferDB_MarkAndUnmark(t *testing.T) {
	for _, newestFirst := range []bool{false, true} {
		t.Run(fmt.Sprint("newestFirst=", newestFirst), func(t *testing.T) {
			k := newKaspiEnv(t)
			u := user{token: k.token}
			card, err := strconv.ParseInt(k.account, 10, 64)
			require.NoError(t, err)
			deposit := k.secondAccount(t, u, "KZT")
			k.save(t, 3, 0, kaspiShop, kaspiRide, kaspiSalary)
			total := k.getAccount(t, k.token, card).Balance
			out, in, back := k.txID(t, kaspiShop.Details), k.txID(t, kaspiSalary.Details), k.txID(t, kaspiRide.Details)

			k.edit(t, k.token, out, map[string]any{"transfer_account_id": deposit}) // с карты на депозит
			k.requireBalances(t, u, map[int64]int64{card: total, deposit: -kaspiShop.Amount})
			k.edit(t, k.token, in, map[string]any{"transfer_account_id": deposit}) // с депозита на карту
			k.requireBalances(t, u, map[int64]int64{card: total, deposit: -kaspiShop.Amount - kaspiSalary.Amount})

			// Пометили, исправили сумму переводом, сняли отметку: в отчёте уже новая сумма.
			k.edit(t, k.token, back, map[string]any{"transfer_account_id": deposit})
			k.edit(t, k.token, back, map[string]any{"amount": 11000})
			got := k.edit(t, k.token, back, map[string]any{"transfer_account_id": 0})
			require.Nil(t, got.TransferAccountID)

			k.checkTotals(t, newestFirst)
			require.Contains(t, k.monthly(t, k.token, "2026-12"), `"total":11000`)
			require.NotContains(t, k.monthly(t, k.token, "2026-12"), "350050")
			require.JSONEq(t, "[]", k.monthly(t, k.token, "2026-11"))

			k.save(t, 0, 3, kaspiShop, kaspiRide, kaspiSalary) // та же выписка: отметки на месте
			k.requireBalances(t, u, map[int64]int64{deposit: -kaspiShop.Amount - kaspiSalary.Amount})
		})
	}
}

// Перевод с депозита на карту, записанный на депозите, виден и при сверке карты с выпиской.
func TestTransferDB_KaspiCompare(t *testing.T) {
	b := newBalanceEnv(t)
	u := user{token: b.token}
	b.load(t, december)
	b.transfer(t, u, "t", b.secondAccount(t, u, "KZT"), b.id, 400)
	got := b.load(t, december)
	require.Zero(t, got.Difference) // перевод 20 декабря, выписка до 5-го
	require.Equal(t, int64(70400), b.getAccount(t, b.token, b.id).Balance)
	b.edit(t, b.token, b.txID(t, ""), map[string]any{"occurred_at": "2026-12-03T00:00:00Z"})
	require.Equal(t, int64(400), b.load(t, december).Difference)
}

func TestTransferDB_Rejected(t *testing.T) {
	e := newEnv(t)
	u, stranger := e.newUser(t, "anya@test.io"), e.newUser(t, "stranger@test.io")
	tenge := e.secondAccount(t, u, "KZT")
	id := e.create(t, u, "k", 500)
	for name, tc := range map[string]struct {
		to, amount int64
		status     int
		code       string
	}{
		"same account":    {u.accountID, 5, 400, "transfer_same_account"},
		"other currency":  {tenge, 5, 400, "transfer_currency_mismatch"},
		"foreign account": {stranger.accountID, 5, 404, "account_not_found"},
	} {
		t.Run(name, func(t *testing.T) {
			r := e.call(t, "POST", "/transfers", u.token, idem(name), transferBody(u.accountID, tc.to, tc.amount))
			require.Equal(t, tc.status, r.status, string(r.body))
			require.Equal(t, tc.code, decode[errResp](t, r.body).Error.Code)

			r, err := e.patch(u.token, id, map[string]any{"transfer_account_id": tc.to})
			require.NoError(t, err)
			require.Equal(t, tc.status, r.status, string(r.body))
			require.Equal(t, tc.code, decode[errResp](t, r.body).Error.Code)
		})
	}

	r := e.call(t, "POST", "/transfers", u.token, idem("zero"), transferBody(u.accountID, tenge, 0))
	require.Equal(t, "invalid_amount", decode[errResp](t, r.body).Error.Code)
	r = e.call(t, "POST", "/transfers", u.token, nil, transferBody(u.accountID, tenge, 5))
	require.Equal(t, "idempotency_key_required", decode[errResp](t, r.body).Error.Code)
	require.Equal(t, int64(1), e.countTx(t))
	require.Equal(t, int64(1), e.countEvents(t))
}

func TestTransferDB_ConcurrentMarks(t *testing.T) {
	e := newEnv(t)
	u := e.newUser(t, "anya@test.io")
	deposit := e.secondAccount(t, u, "USD")
	id := e.create(t, u, "k", 500)
	results, errs := runConcurrently(20, func(i int) (resp, error) {
		return e.patch(u.token, id, map[string]any{"transfer_account_id": deposit * int64(i%2)})
	})
	for i, r := range results {
		require.NoError(t, errs[i])
		require.Equal(t, http.StatusOK, r.status, string(r.body))
	}

	e.checkTotals(t, false)
	e.edit(t, u.token, id, map[string]any{"transfer_account_id": deposit})
	e.checkTotals(t, false)
	require.JSONEq(t, "[]", e.monthly(t, u.token, "2026-12"))
	e.requireBalances(t, u, map[int64]int64{u.accountID: -500, deposit: 500})
}
