//go:build integration

package integration_test

import (
	"fmt"
	"net/http"
	"strconv"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	importerschema "github.com/aykokindwork/financier_tracker/internal/features/importer/schema"
	transactionschema "github.com/aykokindwork/financier_tracker/internal/features/transaction/schema"
	"github.com/aykokindwork/financier_tracker/internal/platform/testutil"
)

const csvHeader = "occurred_at,account,category,amount,description\n"

func (e *env) duplicates(t *testing.T, token, query string) transactionschema.DuplicatesResponse {
	t.Helper()
	r := e.call(t, "GET", "/transactions/duplicates"+query, token, nil, nil)
	require.Equal(t, http.StatusOK, r.status, string(r.body))
	return decode[transactionschema.DuplicatesResponse](t, r.body)
}

func (e *env) ignore(t *testing.T, token string, a, b int64) resp {
	t.Helper()
	return e.call(t, "POST", "/transactions/duplicates/ignore", token, nil, map[string]any{"first_id": a, "second_id": b})
}

// Кофе и два автобуса записали руками, потом загрузили выписку.
func TestDuplicatesDB_ManualThenKaspi(t *testing.T) {
	k := newKaspiEnv(t)
	food := k.newCategory(t, k.token, "Еда", "expense")
	account, err := strconv.ParseInt(k.account, 10, 64)
	require.NoError(t, err)
	manual := func(key string, amount int64, at string) int64 {
		r := k.call(t, "POST", "/transactions", k.token, idem(key), map[string]any{
			"account_id": account, "category_id": food, "amount": amount, "occurred_at": at, "description": "руками",
		})
		require.Equal(t, http.StatusCreated, r.status, string(r.body))
		return decode[txResp](t, r.body).ID
	}
	shop := manual("shop", 350050, "2026-12-01T20:30:00Z") // банк провёл на следующий день
	manual("ride-1", 12000, "2026-12-01T08:00:00Z")
	manual("ride-2", 12000, "2026-12-01T19:00:00Z")
	manual("early", 50000000, "2026-11-30T08:00:00Z") // расход, а зарплата в выписке это доход
	require.Empty(t, k.duplicates(t, k.token, "").Pairs)

	k.save(t, 4, 0, kaspiShop, kaspiRide, kaspiRide, kaspiSalary)
	got := k.duplicates(t, k.token, "")
	require.Len(t, got.Pairs, 3) // магазин и две пары автобусов, а не все четыре сочетания
	require.False(t, got.More)
	seen := map[int64]bool{}
	for _, p := range got.Pairs {
		require.Equal(t, "manual", p.First.Source)
		require.Equal(t, "kaspi", p.Second.Source)
		require.Equal(t, p.First.Amount, p.Second.Amount)
		require.False(t, seen[p.First.ID] || seen[p.Second.ID])
		seen[p.First.ID], seen[p.Second.ID] = true, true
	}

	require.Equal(t, shop, got.Pairs[0].First.ID)
	page := k.duplicates(t, k.token, "?limit=1")
	require.Equal(t, got.Pairs[:1], page.Pairs)
	require.True(t, page.More)

	// «Да, дубль»: удалили лишнюю, пара ушла. Повторная загрузка выписки её не возвращает.
	k.removeOK(t, k.token, got.Pairs[0].Second.ID)
	k.save(t, 0, 4, kaspiShop, kaspiRide, kaspiRide, kaspiSalary)
	require.Equal(t, got.Pairs[1:], k.duplicates(t, k.token, "").Pairs)
	require.Equal(t, got.Pairs[1:2], k.duplicates(t, k.token, "?limit=1").Pairs) // удалённая не занимает место
	k.requireCode(t, k.ignore(t, k.token, got.Pairs[0].First.ID, got.Pairs[0].Second.ID), 404, "not_found")

	// «Это разные»: остались другие сочетания тех же автобусов, но отвеченная пара не возвращается.
	p := got.Pairs[1]
	for range 2 { // повтор запроса не ошибка, порядок номеров не важен
		require.Equal(t, http.StatusNoContent, k.ignore(t, k.token, p.Second.ID, p.First.ID).status)
	}

	for _, next := range k.duplicates(t, k.token, "").Pairs {
		require.NotEqual(t, [2]int64{p.First.ID, p.Second.ID}, [2]int64{next.First.ID, next.Second.ID})
	}
}

// Предупреждение до и после сохранения совпадает с тем, что потом покажет поиск дублей.
func TestDuplicatesDB_KaspiWarns(t *testing.T) {
	k := newKaspiEnv(t)
	food := k.newCategory(t, k.token, "Еда", "expense")
	account, err := strconv.ParseInt(k.account, 10, 64)
	require.NoError(t, err)
	manual := func(key string, account, amount int64, at string) int64 {
		r := k.call(t, "POST", "/transactions", k.token, idem(key), map[string]any{
			"account_id": account, "category_id": food, "amount": amount, "occurred_at": at, "description": "руками",
		})
		require.Equal(t, http.StatusCreated, r.status, string(r.body))
		return decode[txResp](t, r.body).ID
	}
	preview := func(rows ...testutil.KaspiRow) importerschema.KaspiPreviewResponse {
		r := k.uploadKaspi(t, k.token, "?dry_run=true", k.account, testutil.KaspiStatementOf(rows...))
		require.Equal(t, http.StatusOK, r.status, string(r.body))
		return decode[importerschema.KaspiPreviewResponse](t, r.body)
	}

	other := decode[txResp](t, k.call(t, "POST", "/accounts", k.token, nil, map[string]any{"name": "Другой", "currency": "KZT"}).body).ID
	manual("other", other, 350050, "2026-12-02T10:00:00Z") // другой счёт не похож
	manual("far", account, 12000, "2026-11-29T23:59:00Z")  // два дня назад тоже
	require.Zero(t, preview(kaspiShop, kaspiRide, kaspiSalary).Similar)

	shop := manual("shop", account, 350050, "2026-12-03T23:59:00Z") // самый край соседнего дня
	got := preview(kaspiShop, kaspiRide, kaspiSalary)
	require.Equal(t, 1, got.Similar)
	require.Equal(t, &shop, got.Operations[0].SimilarTo)
	require.Nil(t, got.Operations[1].SimilarTo)
	require.False(t, got.Operations[0].Duplicate)

	require.Equal(t, 1, k.save(t, 3, 0, kaspiShop, kaspiRide, kaspiSalary).Similar)
	require.Len(t, k.duplicates(t, k.token, "").Pairs, 1)

	// Та же выписка: всё уже сохранено, предупреждать не о чем.
	again := preview(kaspiShop, kaspiRide, kaspiSalary)
	require.Zero(t, again.Similar)
	require.True(t, again.Operations[0].Duplicate)
	require.Nil(t, again.Operations[0].SimilarTo)
	// Появилась вторая такая же покупка: запись руками уже объяснена первой.
	require.Zero(t, preview(kaspiShop, kaspiShop, kaspiRide, kaspiSalary).Similar)
	require.Zero(t, k.save(t, 1, 3, kaspiShop, kaspiShop, kaspiRide, kaspiSalary).Similar)

	// Банковские копии удалили как дубли, запись руками снова свободна. Повтор выписки их не вернёт, и предупреждения нет.
	for _, p := range k.duplicates(t, k.token, "").Pairs {
		k.removeOK(t, k.token, p.Second.ID)
	}

	for _, p := range k.duplicates(t, k.token, "").Pairs {
		k.removeOK(t, k.token, p.Second.ID)
	}

	require.Empty(t, k.duplicates(t, k.token, "").Pairs)
	require.Zero(t, preview(kaspiShop, kaspiShop, kaspiRide, kaspiSalary).Similar)
}

// Два CSV с пересекающимися датами. Одинаковые строки внутри файла не дубли.
func TestDuplicatesDB_OverlappingFiles(t *testing.T) {
	e := newEnv(t)
	u := e.newUser(t, "csv@test.io")
	e.importOK(t, u.token, "dec", csvHeader+"2026-12-19,Card,Food,5,a\n2026-12-20,Card,Food,7,b\n2026-12-20,Card,Food,7,b\n")
	require.Empty(t, e.duplicates(t, u.token, "").Pairs)
	e.importOK(t, u.token, "dec-2", csvHeader+"2026-12-20,Card,Food,7,b\n2026-12-20,Card,Food,7,b\n2026-12-25,Card,Food,5,c\n")
	got := e.duplicates(t, u.token, "")
	require.Len(t, got.Pairs, 2)
	for _, p := range got.Pairs {
		require.Equal(t, [2]string{"csv", "csv"}, [2]string{p.First.Source, p.Second.Source})
		require.Equal(t, int64(700), p.First.Amount)
	}

	// Поправили сумму: больше не похожи.
	e.edit(t, u.token, got.Pairs[0].First.ID, map[string]any{"amount": 701})
	require.Len(t, e.duplicates(t, u.token, "").Pairs, 1)
}

// Пар больше, чем храним в памяти: приходят самые новые, какой бы ни была сумма.
func TestDuplicatesDB_NewestFirst(t *testing.T) {
	e := newEnv(t)
	u := e.newUser(t, "many@test.io")
	require.NoError(t, e.db.Exec(`INSERT INTO transactions
			(user_id, account_id, category_id, kind, amount, occurred_at, description, idempotency_key, request_hash)
		SELECT (SELECT user_id FROM accounts WHERE id = ?), ?, ?, 'expense', 1 + n * 7919 % 3000,
			'2026-12-31'::timestamptz - n * interval '1 day', '', 'import:' || f || '#' || n, repeat('a', 64)
		FROM generate_series(0, 2999) n, generate_series(1, 2) f`, u.accountID, u.accountID, u.categoryID).Error)
	got := e.duplicates(t, u.token, "?limit=200")
	require.Len(t, got.Pairs, 200)
	require.True(t, got.More)
	for n, p := range got.Pairs {
		require.Equal(t, time.Date(2026, 12, 31-n, 0, 0, 0, 0, time.UTC), p.First.OccurredAt)
		require.Equal(t, p.First.OccurredAt, p.Second.OccurredAt)
	}
}

func TestDuplicatesDB_Rejects(t *testing.T) {
	e := newEnv(t)
	u, stranger := e.newUser(t, "owner@test.io"), e.newUser(t, "stranger@test.io")
	a := e.create(t, u, "a", 700)
	b := e.create(t, u, "b", 700)
	e.importOK(t, u.token, "f", csvHeader+"2026-12-20,Card,Food,7,b\n")
	pair := e.duplicates(t, u.token, "").Pairs[0]

	require.Empty(t, e.duplicates(t, stranger.token, "").Pairs)
	e.requireCode(t, e.ignore(t, stranger.token, pair.First.ID, pair.Second.ID), 404, "not_found")
	e.requireCode(t, e.ignore(t, u.token, a, 999999), 404, "not_found")
	e.requireCode(t, e.ignore(t, u.token, a, a), 400, "not_duplicates")
	e.requireCode(t, e.ignore(t, u.token, a, b), 400, "not_duplicates") // обе руками
	e.requireCode(t, e.ignore(t, "", a, b), 401, "unauthorized")
	for _, body := range []map[string]any{{}, {"first_id": a}, {"first_id": -1, "second_id": b}} {
		require.Equal(t, 400, e.call(t, "POST", "/transactions/duplicates/ignore", u.token, nil, body).status)
	}

	for _, limit := range []string{"-1", "201", "abc"} {
		require.Equal(t, 400, e.call(t, "GET", "/transactions/duplicates?limit="+limit, u.token, nil, nil).status, limit)
	}

	var n int64
	require.NoError(t, e.db.Raw("SELECT count(*) FROM duplicate_ignores").Scan(&n).Error)
	require.Zero(t, n)
}

// Отвечаем на пары по одной, как человек в приложении: список заканчивается, операции остаются на месте.
func TestDuplicatesDB_AnswerAll(t *testing.T) {
	e := newEnv(t)
	u := e.newUser(t, "all@test.io")
	for i := range 3 {
		e.create(t, u, fmt.Sprint("m", i), 700)
	}

	e.importOK(t, u.token, "f", csvHeader+"2026-12-20,Card,Food,7,b\n2026-12-21,Card,Food,7,b\n")
	steps := 0
	for ; ; steps++ {
		require.LessOrEqual(t, steps, 6) // 3 ручные × 2 из файла
		pairs := e.duplicates(t, u.token, "?limit=1").Pairs
		if len(pairs) == 0 {
			break
		}

		require.Equal(t, http.StatusNoContent, e.ignore(t, u.token, pairs[0].First.ID, pairs[0].Second.ID).status)
	}

	require.Equal(t, 6, steps)
	require.Equal(t, int64(5), e.countTx(t))
}
