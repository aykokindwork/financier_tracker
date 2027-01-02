//go:build integration

package integration_test

import (
	"fmt"
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"

	budgetschema "github.com/aykokindwork/financier_tracker/internal/features/budget/schema"
)

func (e *env) setBudget(t *testing.T, token string, category int64, amount any, currency string) resp {
	t.Helper()
	return e.call(t, "PUT", categoryPath(category)+"/budget", token, nil, map[string]any{"amount": amount, "currency": currency})
}

func (e *env) budgets(t *testing.T, token, month string) []budgetschema.BudgetResponse {
	t.Helper()
	r := e.call(t, "GET", "/budgets?month="+month, token, nil, nil)
	require.Equal(t, http.StatusOK, r.status, string(r.body))
	return decode[[]budgetschema.BudgetResponse](t, r.body)
}

func TestBudgetDB_Spent(t *testing.T) {
	e := newEnv(t)
	u := e.newUser(t, "anya@test.io")
	cafe := e.newCategory(t, u.token, "Кафе", "expense")
	require.Equal(t, http.StatusNoContent, e.setBudget(t, u.token, u.categoryID, 1000, "usd").status)
	require.Equal(t, http.StatusNoContent, e.setBudget(t, u.token, cafe, 50, "USD").status)
	requireFood := func(month string, spent int64, exceeded bool) {
		t.Helper()
		got := e.budgets(t, u.token, month)
		require.Len(t, got, 2)
		require.Equal(t, budgetschema.BudgetResponse{
			CategoryID: u.categoryID, Category: "Food", Currency: "USD",
			Limit: 1000, Spent: spent, Left: 1000 - spent, Exceeded: exceeded,
		}, got[0])
		require.Zero(t, got[1].Spent) // «Кафе»: покупки другой категории сюда не попали
	}
	requireFood("2026-12", 0, false)

	e.addAt(t, u, u.categoryID, 1, "2026-11-30T23:59:59Z")
	first := e.addAt(t, u, u.categoryID, 600, "2026-12-01T00:00:00Z")
	e.addAt(t, u, u.categoryID, 400, "2026-12-31T23:59:59Z")
	e.addAt(t, u, u.categoryID, 7, "2027-01-01T00:00:00Z")
	requireFood("2026-11", 1, false)
	requireFood("2026-12", 1000, false) // ровно лимит это не превышение
	requireFood("2027-01", 7, false)

	e.edit(t, u.token, first, map[string]any{"amount": 601})
	requireFood("2026-12", 1001, true)

	tenge := u
	tenge.accountID = e.secondAccount(t, u, "KZT")
	e.addAt(t, tenge, u.categoryID, 5000, "2026-12-10T00:00:00Z") // другая валюта
	requireFood("2026-12", 1001, true)

	e.edit(t, u.token, first, map[string]any{"transfer_account_id": e.secondAccount(t, u, "USD")}) // стала переводом
	requireFood("2026-12", 400, false)
	e.edit(t, u.token, first, map[string]any{"transfer_account_id": 0})
	e.removeOK(t, u.token, first)
	requireFood("2026-12", 400, false)
}

func TestBudgetDB_ChangeAndDelete(t *testing.T) {
	e := newEnv(t)
	u, stranger := e.newUser(t, "anya@test.io"), e.newUser(t, "stranger@test.io")
	salary := e.newCategory(t, u.token, "Зарплата", "income")
	path := categoryPath(u.categoryID) + "/budget"

	e.requireCode(t, e.setBudget(t, u.token, salary, 5, "USD"), 400, "budget_needs_expense")
	e.requireCode(t, e.setBudget(t, u.token, u.categoryID, 0, "USD"), 400, "invalid_amount")
	e.requireCode(t, e.setBudget(t, u.token, u.categoryID, 5, "US"), 400, "invalid_request")
	e.requireCode(t, e.setBudget(t, stranger.token, u.categoryID, 5, "USD"), 404, "not_found")
	e.requireCode(t, e.call(t, "DELETE", path, u.token, nil, nil), 404, "not_found")
	e.requireCode(t, e.call(t, "GET", "/budgets", u.token, nil, nil), 400, "invalid_request")
	require.Empty(t, e.budgets(t, u.token, "2026-12"))

	require.Equal(t, http.StatusNoContent, e.setBudget(t, u.token, u.categoryID, 5, "USD").status)
	require.Equal(t, http.StatusNoContent, e.setBudget(t, u.token, u.categoryID, 9, "KZT").status) // заменил
	got := e.budgets(t, u.token, "2026-12")
	require.Len(t, got, 1)
	require.Equal(t, int64(9), got[0].Limit)
	require.Equal(t, "KZT", got[0].Currency)

	require.Empty(t, e.budgets(t, stranger.token, "2026-12"))
	e.requireCode(t, e.call(t, "DELETE", path, stranger.token, nil, nil), 404, "not_found")
	require.Equal(t, http.StatusNoContent, e.call(t, "DELETE", path, u.token, nil, nil).status)
	require.Empty(t, e.budgets(t, u.token, "2026-12"))

	require.Equal(t, http.StatusNoContent, e.setBudget(t, u.token, u.categoryID, 5, "USD").status)
	require.Equal(t, http.StatusNoContent, e.call(t, "DELETE", categoryPath(u.categoryID), u.token, nil, nil).status)
	require.Empty(t, e.budgets(t, u.token, "2026-12"))
	e.requireCode(t, e.setBudget(t, u.token, u.categoryID, 5, "USD"), 404, "not_found")
}

// Лимит и удаление категории одновременно: лимита у удалённой категории быть не должно.
func TestBudgetDB_ConcurrentWithCategoryDelete(t *testing.T) {
	e := newEnv(t)
	u := e.newUser(t, "anya@test.io")
	for round := range 15 {
		id := e.newCategory(t, u.token, fmt.Sprint(round), "expense")
		results, errs := runConcurrently(8, func(i int) (resp, error) {
			if i == 0 {
				return e.doRequest("DELETE", categoryPath(id), u.token, nil, nil)
			}

			return e.doRequest("PUT", categoryPath(id)+"/budget", u.token, nil, map[string]any{"amount": i, "currency": "USD"})
		})
		for i, r := range results {
			require.NoError(t, errs[i])
			require.Contains(t, []int{http.StatusNoContent, http.StatusNotFound}, r.status, string(r.body))
		}
	}

	require.Empty(t, e.budgets(t, u.token, "2026-12"))
	var left int64
	require.NoError(t, e.db.Raw("SELECT COUNT(*) FROM budgets").Scan(&left).Error)
	require.Zero(t, left)
}
