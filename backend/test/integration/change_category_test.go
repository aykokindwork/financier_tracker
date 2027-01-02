//go:build integration

package integration_test

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"slices"
	"strconv"
	"testing"

	"github.com/stretchr/testify/require"

	importerschema "github.com/aykokindwork/financier_tracker/internal/features/importer/schema"
	outboxmodel "github.com/aykokindwork/financier_tracker/internal/features/outbox/model"
	reportrepository "github.com/aykokindwork/financier_tracker/internal/features/report/repository"
	reportservice "github.com/aykokindwork/financier_tracker/internal/features/report/service"
	transactionschema "github.com/aykokindwork/financier_tracker/internal/features/transaction/schema"
	"github.com/aykokindwork/financier_tracker/internal/platform/brokers/kafkax"
	"github.com/aykokindwork/financier_tracker/internal/platform/testutil"
)

func (e *env) newCategory(t *testing.T, token, name, kind string) int64 {
	t.Helper()
	r := e.call(t, "POST", "/categories", token, nil, map[string]any{"name": name, "kind": kind})
	require.Equal(t, http.StatusCreated, r.status, string(r.body))
	return decode[txResp](t, r.body).ID
}

func (e *env) patchCategory(token string, id, categoryID int64, remember bool) (resp, error) {
	return e.doRequest("PATCH", fmt.Sprintf("/transactions/%d", id), token, nil,
		map[string]any{"category_id": categoryID, "remember": remember})
}

func (e *env) patchOK(t *testing.T, token string, id, categoryID int64, remember bool) {
	t.Helper()
	r, err := e.patchCategory(token, id, categoryID, remember)
	require.NoError(t, err)
	require.Equal(t, http.StatusOK, r.status, string(r.body))
	require.Equal(t, categoryID, decode[transactionschema.TransactionResponse](t, r.body).CategoryID)
}

func (e *env) txID(t *testing.T, description string) int64 {
	t.Helper()
	var id int64
	require.NoError(t, e.db.Raw("SELECT id FROM transactions WHERE description = ? ORDER BY id LIMIT 1", description).Scan(&id).Error)
	require.NotZero(t, id)
	return id
}

// checkTotals применяет все события (каждое дважды, как при повторной доставке) и сверяет суммы
// тем же запросом, что и make reconcile.
func (e *env) checkTotals(t *testing.T, newestFirst bool) {
	t.Helper()
	var events []outboxmodel.OutboxEvent
	require.NoError(t, e.db.Raw("SELECT id, event_type, payload FROM outbox_events ORDER BY id").Scan(&events).Error)
	if newestFirst {
		slices.Reverse(events)
	}

	agg := reportservice.NewAggregator(reportrepository.NewAggregateRepository(e.db))
	for _, ev := range events {
		for range 2 {
			require.NoError(t, agg.Handle(context.Background(), kafkax.Message{
				Value:   ev.Payload,
				Headers: map[string]string{"event_id": strconv.FormatInt(ev.ID, 10), "event_type": ev.EventType},
			}))
		}
	}

	query, err := os.ReadFile("../../scripts/reconcile.sql")
	require.NoError(t, err)
	var diff []map[string]any
	require.NoError(t, e.db.Raw(string(query)).Scan(&diff).Error)
	require.Empty(t, diff)
}

func TestChangeCategoryDB_TotalsStayCorrect(t *testing.T) {
	for _, newestFirst := range []bool{false, true} { // события могут прийти и не по порядку
		t.Run(fmt.Sprint("newestFirst=", newestFirst), func(t *testing.T) {
			k := newKaspiEnv(t)
			k.save(t, 4, 0, kaspiShop, kaspiRide, kaspiRide, kaspiSalary)
			fun := k.newCategory(t, k.token, "Развлечения", "expense")
			trips := k.newCategory(t, k.token, "Поездки", "expense")

			k.patchOK(t, k.token, k.txID(t, kaspiShop.Details), fun, false)
			k.patchOK(t, k.token, k.txID(t, kaspiShop.Details), trips, false) // и ещё раз
			k.patchOK(t, k.token, k.txID(t, kaspiShop.Details), trips, false) // та же категория: без события
			k.patchOK(t, k.token, k.txID(t, kaspiRide.Details), trips, false)
			require.Equal(t, int64(4+3), k.countEvents(t))

			k.checkTotals(t, newestFirst)
			raw := k.call(t, "GET", "/reports/categories?from=2026-12-01T00:00:00Z&to=2026-12-31T23:59:59Z", k.token, nil, nil)
			monthly := k.call(t, "GET", "/reports/monthly?month=2026-12", k.token, nil, nil)
			require.JSONEq(t, string(raw.body), string(monthly.body))
		})
	}
}

func TestChangeCategoryDB_RememberedForNextImport(t *testing.T) {
	k := newKaspiEnv(t)
	person := testutil.KaspiRow{Date: "02.12.26", Amount: 500000, Details: "Тест Т."}
	k.save(t, 2, 0, person, kaspiShop)
	debts := k.newCategory(t, k.token, "Долги", "income")
	home := k.newCategory(t, k.token, "Дом", "expense")
	gifts := k.newCategory(t, k.token, "Подарки", "expense")

	k.patchOK(t, k.token, k.txID(t, person.Details), debts, true)
	k.patchOK(t, k.token, k.txID(t, kaspiShop.Details), home, true)
	k.patchOK(t, k.token, k.txID(t, kaspiShop.Details), gifts, true) // новое правило заменяет старое

	// Следующая выписка: тот же магазин другим регистром и расход тому же человеку.
	shop, spent := kaspiShop, person
	shop.Date, shop.Details = "03.12.26", "МАГАЗИН  ромашка"
	spent.Date, spent.Amount = "03.12.26", -500000
	r := k.uploadKaspi(t, k.token, "?dry_run=true", k.account, testutil.KaspiStatementOf(shop, spent, person, kaspiShop))
	require.Equal(t, http.StatusOK, r.status, string(r.body))
	ops := decode[importerschema.KaspiPreviewResponse](t, r.body).Operations
	require.Equal(t, "Подарки", ops[0].Category)
	require.Equal(t, "Без категории", ops[1].Category) // правило для дохода расходу не подходит
	require.Equal(t, "Долги", ops[2].Category)

	k.save(t, 2, 2, shop, spent, person, kaspiShop)
	k.checkTotals(t, false)
}

func TestChangeCategoryDB_Rejected(t *testing.T) {
	k := newKaspiEnv(t)
	stranger := k.newUser(t, "stranger@example.com")
	k.save(t, 1, 0, kaspiShop)
	id := k.txID(t, kaspiShop.Details)
	own := k.newCategory(t, k.token, "Дом", "expense")
	income := k.newCategory(t, k.token, "Премия", "income")

	for name, tc := range map[string]struct {
		token        string
		id, category int64
		status       int
		code         string
	}{
		"foreign transaction": {stranger.token, id, stranger.categoryID, 404, "not_found"},
		"foreign category":    {k.token, id, stranger.categoryID, 404, "category_not_found"},
		"other kind":          {k.token, id, income, 400, "category_kind_mismatch"},
		"no transaction":      {k.token, 999999, own, 404, "not_found"},
	} {
		t.Run(name, func(t *testing.T) {
			r, err := k.patchCategory(tc.token, tc.id, tc.category, true)
			require.NoError(t, err)
			require.Equal(t, tc.status, r.status, string(r.body))
			require.Equal(t, tc.code, decode[errResp](t, r.body).Error.Code)
		})
	}

	require.Equal(t, int64(1), k.countEvents(t))
	require.Zero(t, k.countRules(t))
}

func (e *env) countRules(t *testing.T) int64 {
	t.Helper()
	var n int64
	require.NoError(t, e.db.Raw("SELECT COUNT(*) FROM category_rules").Scan(&n).Error)
	return n
}

func TestChangeCategoryDB_EmptyDescription(t *testing.T) {
	e := newEnv(t)
	u := e.newUser(t, "a@b.com")
	body := txBody(u, 100)
	body["description"] = ""
	r := e.call(t, "POST", "/transactions", u.token, idem("k"), body)
	require.Equal(t, http.StatusCreated, r.status, string(r.body))
	id := decode[txResp](t, r.body).ID
	other := e.newCategory(t, u.token, "Дом", "expense")

	r, err := e.patchCategory(u.token, id, other, true)
	require.NoError(t, err)
	require.Equal(t, "nothing_to_remember", decode[errResp](t, r.body).Error.Code)
	e.patchOK(t, u.token, id, other, false)
}

// Событие не записалось: категория и правило тоже не должны измениться.
func TestChangeCategoryDB_Atomic(t *testing.T) {
	k := newKaspiEnv(t)
	k.save(t, 1, 0, kaspiShop)
	other := k.newCategory(t, k.token, "Дом", "expense")
	require.NoError(t, k.db.Exec("ALTER TABLE outbox_events ADD CONSTRAINT boom CHECK (false) NOT VALID").Error)
	t.Cleanup(func() { k.db.Exec("ALTER TABLE outbox_events DROP CONSTRAINT boom") })

	r, err := k.patchCategory(k.token, k.txID(t, kaspiShop.Details), other, true)
	require.NoError(t, err)
	require.Equal(t, http.StatusInternalServerError, r.status)
	require.Equal(t, "Без категории", k.categoryOf(t, kaspiShop.Details))
	require.Zero(t, k.countRules(t))
}

func TestChangeCategoryDB_Concurrent(t *testing.T) {
	k := newKaspiEnv(t)
	k.save(t, 1, 0, kaspiShop)
	id := k.txID(t, kaspiShop.Details)
	categories := []int64{
		k.newCategory(t, k.token, "Дом", "expense"),
		k.newCategory(t, k.token, "Дача", "expense"),
		k.newCategory(t, k.token, "Гараж", "expense"),
	}

	results, errs := runConcurrently(12, func(i int) (resp, error) {
		return k.patchCategory(k.token, id, categories[i%len(categories)], true)
	})
	for i, r := range results {
		require.NoError(t, errs[i])
		require.Equal(t, http.StatusOK, r.status, string(r.body))
	}

	require.Equal(t, int64(1), k.countRules(t))
	k.checkTotals(t, false)
}
