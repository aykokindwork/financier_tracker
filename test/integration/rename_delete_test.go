//go:build integration

package integration_test

import (
	"fmt"
	"net/http"
	"strconv"
	"testing"

	"github.com/stretchr/testify/require"
)

func accountPath(id int64) string  { return fmt.Sprintf("/accounts/%d", id) }
func categoryPath(id int64) string { return fmt.Sprintf("/categories/%d", id) }

func (e *env) requireCode(t *testing.T, r resp, status int, code string) {
	t.Helper()
	require.Equal(t, status, r.status, string(r.body))
	require.Equal(t, code, decode[errResp](t, r.body).Error.Code)
}

func TestRenameDB(t *testing.T) {
	e := newEnv(t)
	u, stranger := e.newUser(t, "anya@test.io"), e.newUser(t, "stranger@test.io")
	e.secondAccount(t, u, "USD") // «Депозит USD»
	e.newCategory(t, u.token, "Кафе", "expense")
	e.create(t, u, "k", 500)

	for path, taken := range map[string]string{accountPath(u.accountID): "Депозит USD", categoryPath(u.categoryID): "Кафе"} {
		t.Run(path, func(t *testing.T) {
			r := e.call(t, "PATCH", path, u.token, nil, map[string]any{"name": "  Новое  "})
			require.Equal(t, http.StatusOK, r.status, string(r.body))
			require.Contains(t, string(r.body), `"name":"Новое"`)

			e.requireCode(t, e.call(t, "PATCH", path, u.token, nil, map[string]any{"name": taken}), 409, "already_exists")
			e.requireCode(t, e.call(t, "PATCH", path, u.token, nil, map[string]any{"name": "  "}), 400, "invalid_name")
			e.requireCode(t, e.call(t, "PATCH", path, u.token, nil, map[string]any{}), 400, "invalid_request")
			e.requireCode(t, e.call(t, "PATCH", path, stranger.token, nil, map[string]any{"name": "x"}), 404, "not_found")
			e.requireCode(t, e.call(t, "DELETE", path, stranger.token, nil, nil), 404, "not_found")
		})
	}

	report := e.call(t, "GET", "/reports/categories", u.token, nil, nil)
	require.Contains(t, string(report.body), `"category":"Новое"`)
	require.Equal(t, int64(-500), e.getAccount(t, u.token, u.accountID).Balance)
}

func TestDeleteRefsDB_OnlyEmpty(t *testing.T) {
	for _, newestFirst := range []bool{false, true} {
		t.Run(fmt.Sprint("newestFirst=", newestFirst), func(t *testing.T) {
			e := newEnv(t)
			u := e.newUser(t, "anya@test.io")
			deposit := e.secondAccount(t, u, "USD")
			food := e.create(t, u, "food", 500)
			transfer := e.transfer(t, u, "t", u.accountID, deposit, 100)

			e.requireCode(t, e.call(t, "DELETE", accountPath(u.accountID), u.token, nil, nil), 409, "account_in_use")
			e.requireCode(t, e.call(t, "DELETE", accountPath(deposit), u.token, nil, nil), 409, "account_in_use") // второй счёт перевода
			e.requireCode(t, e.call(t, "DELETE", categoryPath(u.categoryID), u.token, nil, nil), 409, "category_in_use")

			e.removeOK(t, u.token, food)
			e.removeOK(t, u.token, transfer)
			for _, path := range []string{accountPath(u.accountID), accountPath(deposit), categoryPath(u.categoryID)} {
				require.Equal(t, http.StatusNoContent, e.call(t, "DELETE", path, u.token, nil, nil).status)
				e.requireCode(t, e.call(t, "DELETE", path, u.token, nil, nil), 404, "not_found")
				e.requireCode(t, e.call(t, "PATCH", path, u.token, nil, map[string]any{"name": "x"}), 404, "not_found")
			}

			require.JSONEq(t, "[]", string(e.call(t, "GET", "/accounts", u.token, nil, nil).body))
			e.requireCode(t, e.call(t, "GET", accountPath(deposit), u.token, nil, nil), 404, "not_found")
			require.NotContains(t, string(e.call(t, "GET", "/categories", u.token, nil, nil).body), "Food")
			r := e.call(t, "POST", "/transactions", u.token, idem("new"), txBody(u, 5))
			e.requireCode(t, r, 404, "account_not_found")

			e.secondAccount(t, u, "USD") // имя свободно
			e.newCategory(t, u.token, "Food", "income")
			e.checkTotals(t, newestFirst) // события обработаны уже после удаления счёта
		})
	}
}

// Удалили категорию с правилом: импорт создаёт свою категорию заново и кладёт операции туда.
func TestDeleteRefsDB_CategoryWithRule(t *testing.T) {
	k := newKaspiEnv(t)
	k.save(t, 1, 0, kaspiShop)
	id := k.txID(t, kaspiShop.Details)
	original := k.categoryOf(t, kaspiShop.Details)
	fun := k.newCategory(t, k.token, "Развлечения", "expense")
	k.patchOK(t, k.token, id, fun, true)
	k.removeOK(t, k.token, id)
	require.Equal(t, http.StatusNoContent, k.call(t, "DELETE", categoryPath(fun), k.token, nil, nil).status)
	require.Zero(t, k.countRules(t))

	var old int64
	require.NoError(t, k.db.Raw("SELECT id FROM categories WHERE name = ?", original).Scan(&old).Error)
	require.Equal(t, http.StatusNoContent, k.call(t, "DELETE", categoryPath(old), k.token, nil, nil).status)

	k.save(t, 0, 1, kaspiShop) // удалённая операция не вернулась
	k.save(t, 1, 1, kaspiShop, kaspiShop)
	var live string
	require.NoError(t, k.db.Raw(`SELECT c.name FROM transactions t JOIN categories c ON c.id = t.category_id
		WHERE t.deleted_at IS NULL AND c.deleted_at IS NULL`).Scan(&live).Error)
	require.Equal(t, original, live)
}

// Удаление и запись операции одновременно: живой операции в удалённом счёте или категории быть не должно.
func TestDeleteRefsDB_Concurrent(t *testing.T) {
	e := newEnv(t)
	u := e.newUser(t, "anya@test.io")
	for round := range 15 {
		name := strconv.Itoa(round)
		r := e.call(t, "POST", "/accounts", u.token, nil, map[string]any{"name": name, "currency": "USD"})
		account := decode[txResp](t, r.body).ID
		category := e.newCategory(t, u.token, name, "expense")
		moved := e.create(t, u, "moved"+name, 5)
		body := txBody(u, 5)
		body["account_id"], body["category_id"] = account, category
		csv := csvOf([]string{fmt.Sprintf("2026-12-20,%s,%s,1.00,row", name, name)})

		results, errs := runConcurrently(10, func(i int) (resp, error) {
			switch i % 5 {
			case 0:
				return e.doRequest("DELETE", accountPath(account), u.token, nil, nil)
			case 1:
				return e.doRequest("DELETE", categoryPath(category), u.token, nil, nil)
			case 2:
				return e.doRequest("POST", "/transactions", u.token, idem(fmt.Sprint(name, "-", i)), body)
			case 3:
				return e.patch(u.token, moved, map[string]any{"category_id": category, "transfer_account_id": account})
			default:
				return e.upload(u.token, fmt.Sprint("csv", name, "-", i), csv)
			}
		})
		for i, r := range results {
			require.NoError(t, errs[i])
			require.Less(t, r.status, 500, string(r.body))
		}
	}

	var broken int64
	require.NoError(t, e.db.Raw(`SELECT COUNT(*) FROM transactions t
		JOIN categories c ON c.id = t.category_id
		JOIN accounts a ON a.id IN (t.account_id, t.transfer_account_id)
		WHERE t.deleted_at IS NULL AND (a.deleted_at IS NOT NULL OR c.deleted_at IS NOT NULL)`).Scan(&broken).Error)
	require.Zero(t, broken)
	e.checkTotals(t, false)
}
