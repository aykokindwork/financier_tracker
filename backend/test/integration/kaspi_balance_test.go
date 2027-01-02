//go:build integration

package integration_test

import (
	"net/http"
	"strconv"
	"testing"

	"github.com/stretchr/testify/require"

	accountschema "github.com/aykokindwork/financier_tracker/internal/features/account/schema"
	importerschema "github.com/aykokindwork/financier_tracker/internal/features/importer/schema"
	"github.com/aykokindwork/financier_tracker/internal/platform/testutil"
)

type balanceEnv struct {
	kaspiEnv
	id int64
}

func newBalanceEnv(t *testing.T) balanceEnv {
	t.Helper()
	k := newKaspiEnv(t)
	id, err := strconv.ParseInt(k.account, 10, 64)
	require.NoError(t, err)
	return balanceEnv{k, id}
}

// load сначала смотрит dry_run, потом сохраняет: обещанное и сделанное должны совпасть.
func (b balanceEnv) load(t *testing.T, file []byte) *importerschema.KaspiBalance {
	t.Helper()
	before := b.getAccount(t, b.token, b.id)
	r := b.uploadKaspi(t, b.token, "?dry_run=true", b.account, file)
	require.Equal(t, http.StatusOK, r.status, string(r.body))
	promised := decode[importerschema.KaspiPreviewResponse](t, r.body).Balance
	require.Equal(t, before, b.getAccount(t, b.token, b.id)) // dry_run ничего не записал

	r = b.uploadKaspi(t, b.token, "?dry_run=false", b.account, file)
	require.Equal(t, http.StatusOK, r.status, string(r.body))
	got := decode[importerschema.KaspiImportResponse](t, r.body).Balance
	require.Equal(t, promised, got)
	return got
}

func (b balanceEnv) requireAccount(t *testing.T, balance, opening int64, date, source string) {
	t.Helper()
	a := b.getAccount(t, b.token, b.id)
	require.Equal(t, balance, a.Balance)
	require.Equal(t, &accountschema.OpeningResponse{Amount: opening, Date: date, Source: source}, a.Opening)
}

var (
	november = testutil.KaspiStatementFor("01.11.26", "30.11.26", 50000,
		testutil.KaspiRow{Date: "30.11.26", Amount: -7000, Details: "Обувь"},
		testutil.KaspiRow{Date: "01.11.26", Amount: 20000, Details: "Подарок"})
	december = testutil.KaspiStatementFor("01.12.26", "05.12.26", 63000,
		testutil.KaspiRow{Date: "05.12.26", Amount: -900, Details: "Такси", Pending: true},
		testutil.KaspiRow{Date: "04.12.26", Amount: -3000, Details: "Книги"},
		testutil.KaspiRow{Date: "01.12.26", Amount: 10000, Details: "Возврат"})
)

func TestKaspiBalanceDB_TakesNewest(t *testing.T) {
	b := newBalanceEnv(t)
	require.Equal(t, &importerschema.KaspiBalance{Date: "2026-11-30", Statement: 63000, Account: 63000, OpeningUpdated: true}, b.load(t, november))
	b.requireAccount(t, 63000, 50000, "2026-10-31", "statement")

	// Заблокированные 9 ₸ не сохранены, поэтому их нет и в остатке.
	want := &importerschema.KaspiBalance{Date: "2026-12-05", Statement: 70000, Account: 70000, OpeningUpdated: true}
	require.Equal(t, want, b.load(t, december))
	b.requireAccount(t, 70000, 63000, "2026-11-30", "statement")

	// Повтор и старая выписка точку отсчёта назад не сдвигают.
	want.OpeningUpdated = false
	require.Equal(t, want, b.load(t, december))
	got := b.load(t, november)
	require.NotNil(t, got) // точка отсчёта стоит на последнем дне выписки, сравнить можно
	require.Zero(t, got.Difference)
	b.requireAccount(t, 70000, 63000, "2026-11-30", "statement")
}

func TestKaspiBalanceDB_OldStatementAfterNew(t *testing.T) {
	b := newBalanceEnv(t)
	b.load(t, december)
	b.load(t, november)
	b.requireAccount(t, 70000, 63000, "2026-11-30", "statement")
}

func TestKaspiBalanceDB_ManualWins(t *testing.T) {
	b := newBalanceEnv(t)
	require.Equal(t, http.StatusOK, b.setOpening(t, b.token, b.id, 12500, "2026-12-02").status)
	got := b.load(t, december)
	require.False(t, got.OpeningUpdated)
	require.Equal(t, int64(9500), got.Account) // возврат 1 декабря уже учтён в точке отсчёта
	require.Equal(t, int64(9500-70000), got.Difference)
	b.requireAccount(t, 9500, 12500, "2026-12-02", "manual")

	require.Nil(t, b.load(t, november)) // точка отсчёта позже выписки, сравнить не с чем

	// Ввод руками заменяет и точку, взятую из выписки.
	auto := newBalanceEnv(t)
	auto.load(t, november)
	require.Equal(t, http.StatusOK, auto.setOpening(t, auto.token, auto.id, 1, "2026-10-01").status)
	auto.load(t, december)
	auto.requireAccount(t, 1+13000+7000, 1, "2026-10-01", "manual")
}

// Разница показывает, что в учёте лишнее или исправленное.
func TestKaspiBalanceDB_ShowsDifference(t *testing.T) {
	b := newBalanceEnv(t)
	b.load(t, december)
	b.edit(t, b.token, b.txID(t, "Книги"), map[string]any{"amount": 2500})
	got := b.load(t, december)
	require.Equal(t, int64(500), got.Difference)
	require.Equal(t, int64(70500), got.Account)
	b.removeOK(t, b.token, b.txID(t, "Возврат"))
	require.Equal(t, int64(500-10000), b.load(t, december).Difference)
}

// В шапке нет дат: операции сохраняются, точку отсчёта не трогаем.
func TestKaspiBalanceDB_NoDates(t *testing.T) {
	b := newBalanceEnv(t)
	require.Nil(t, b.load(t, testutil.KaspiStatementOf(kaspiShop)))
	require.Nil(t, b.getAccount(t, b.token, b.id).Opening)
}

// Человек вводит остаток, пока идёт импорт. В каком бы порядке ни вышло, остаётся введённое.
func TestKaspiBalanceDB_ManualDuringImport(t *testing.T) {
	b := newBalanceEnv(t)
	for range 10 {
		require.NoError(t, b.db.Exec("UPDATE accounts SET opening_amount = NULL, opening_date = NULL, opening_source = NULL").Error)
		results, errs := runConcurrently(6, func(i int) (resp, error) {
			if i == 3 {
				return b.doRequest("PUT", "/accounts/"+b.account+"/opening", b.token, nil, map[string]any{"amount": 77, "date": "2026-10-01"})
			}

			return b.postKaspi(b.token, "?dry_run=false", b.account, december)
		})
		for i, r := range results {
			require.NoError(t, errs[i])
			require.Equal(t, http.StatusOK, r.status, string(r.body))
		}

		require.Equal(t, "manual", b.getAccount(t, b.token, b.id).Opening.Source)
	}
}
