//go:build integration

package integration_test

import (
	"bytes"
	"io"
	"mime/multipart"
	"net/http"
	"strconv"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"

	categorymodel "github.com/aykokindwork/financier_tracker/internal/features/category/model"
	importerschema "github.com/aykokindwork/financier_tracker/internal/features/importer/schema"
	"github.com/aykokindwork/financier_tracker/internal/platform/testutil"
)

// postKaspi без require: вызывается и из горутин.
func (e *env) postKaspi(token, query, accountID string, file []byte) (resp, error) {
	var body bytes.Buffer
	w := multipart.NewWriter(&body)
	if err := w.WriteField("account_id", accountID); err != nil {
		return resp{}, err
	}

	part, err := w.CreateFormFile("file", "statement.pdf")
	if err != nil {
		return resp{}, err
	}

	if _, err := part.Write(file); err != nil {
		return resp{}, err
	}

	if err := w.Close(); err != nil {
		return resp{}, err
	}

	req, err := http.NewRequest(http.MethodPost, e.srv.URL+"/transactions/import/kaspi"+query, &body)
	if err != nil {
		return resp{}, err
	}

	req.Header.Set("Content-Type", w.FormDataContentType())
	req.Header.Set("Authorization", "Bearer "+token)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return resp{}, err
	}
	defer res.Body.Close()
	b, err := io.ReadAll(res.Body)
	return resp{status: res.StatusCode, header: res.Header, body: b}, err
}

func (e *env) uploadKaspi(t *testing.T, token, query, accountID string, file []byte) resp {
	t.Helper()
	r, err := e.postKaspi(token, query, accountID, file)
	require.NoError(t, err)
	return r
}

func TestKaspiDB_DryRun(t *testing.T) {
	e := newEnv(t)
	owner := e.newUser(t, "kaspi-owner@example.com")
	stranger := e.newUser(t, "kaspi-stranger@example.com")
	r := e.call(t, "POST", "/accounts", owner.token, nil, map[string]any{"name": "Kaspi", "currency": "KZT"})
	require.Equal(t, http.StatusCreated, r.status, string(r.body))
	kzt := strconv.FormatInt(decode[txResp](t, r.body).ID, 10)
	usd := strconv.FormatInt(owner.accountID, 10)
	file := testutil.BuildPDF(testutil.KaspiStatement())

	r = e.uploadKaspi(t, owner.token, "?dry_run=true", kzt, file)
	require.Equal(t, http.StatusOK, r.status, string(r.body))
	got := decode[importerschema.KaspiPreviewResponse](t, r.body)
	require.Equal(t, 5, got.TotalRows)
	require.Equal(t, 1, got.Pending)
	require.Zero(t, got.Failed)
	require.True(t, got.Totals.Match)
	require.Len(t, got.Operations, 4)
	require.Equal(t, "expense", got.Operations[0].Kind)
	require.Equal(t, int64(12000), got.Operations[0].Amount)
	require.Equal(t, "income", got.Operations[3].Kind)

	for name, tc := range map[string]struct {
		token, query, account string
		file                  []byte
		status                int
		code                  string
	}{
		"foreign account": {stranger.token, "?dry_run=true", kzt, file, 404, "account_not_found"},
		"not KZT":         {owner.token, "?dry_run=true", usd, file, 400, "invalid_account_currency"},
		"bad account id":  {owner.token, "?dry_run=true", "abc", file, 400, "invalid_account_id"},
		"not a pdf":       {owner.token, "?dry_run=true", kzt, []byte("hello"), 400, "kaspi_invalid_file"},
		"bad dry_run":     {owner.token, "?dry_run=1", kzt, file, 400, "invalid_dry_run"},
		"no dry_run":      {owner.token, "", kzt, file, 400, "invalid_dry_run"},
		"save to foreign": {stranger.token, "?dry_run=false", kzt, file, 404, "account_not_found"},
	} {
		t.Run(name, func(t *testing.T) {
			r := e.uploadKaspi(t, tc.token, tc.query, tc.account, tc.file)
			require.Equal(t, tc.status, r.status, string(r.body))
			require.Equal(t, tc.code, decode[errResp](t, r.body).Error.Code)
		})
	}

	// dry_run ничего не записал: ни операций, ни категорий (по одной создал newUser).
	require.Zero(t, e.countTx(t))
	var categories int64
	require.NoError(t, e.db.Model(&categorymodel.Category{}).Count(&categories).Error)
	require.Equal(t, int64(2), categories)
}

type kaspiEnv struct {
	*env
	token, account string
}

func newKaspiEnv(t *testing.T) kaspiEnv {
	t.Helper()
	e := newEnv(t)
	u := e.newUser(t, "kaspi@example.com")
	r := e.call(t, "POST", "/accounts", u.token, nil, map[string]any{"name": "Kaspi", "currency": "KZT"})
	require.Equal(t, http.StatusCreated, r.status, string(r.body))
	return kaspiEnv{env: e, token: u.token, account: strconv.FormatInt(decode[txResp](t, r.body).ID, 10)}
}

// save загружает выписку и проверяет число новых операций и дублей.
func (k kaspiEnv) save(t *testing.T, imported, duplicates int, rows ...testutil.KaspiRow) importerschema.KaspiImportResponse {
	t.Helper()
	r := k.uploadKaspi(t, k.token, "?dry_run=false", k.account, testutil.KaspiStatementOf(rows...))
	require.Equal(t, http.StatusOK, r.status, string(r.body))
	got := decode[importerschema.KaspiImportResponse](t, r.body)
	require.Equal(t, imported, got.Imported, "imported")
	require.Equal(t, duplicates, got.Duplicates, "duplicates")
	require.Zero(t, got.Failed, "failed")
	return got
}

func (k kaspiEnv) sum(t *testing.T) int64 {
	t.Helper()
	var n int64
	require.NoError(t, k.db.Raw(
		"SELECT COALESCE(SUM(CASE kind WHEN 'income' THEN amount ELSE -amount END), 0) FROM transactions").Scan(&n).Error)
	return n
}

var (
	kaspiSalary = testutil.KaspiRow{Date: "30.11.26", Amount: 50000000, Details: "Зарплата"}
	kaspiRide   = testutil.KaspiRow{Date: "01.12.26", Amount: -12000, Details: "Автобус"}
	kaspiShop   = testutil.KaspiRow{Date: "02.12.26", Amount: -350050, Details: "Магазин Ромашка"}
)

func TestKaspiDB_SameFileTwice(t *testing.T) {
	k := newKaspiEnv(t)
	rows := []testutil.KaspiRow{kaspiShop, kaspiRide, kaspiRide, kaspiRide, kaspiSalary}

	k.save(t, 5, 0, rows...) // три одинаковые поездки за день сохраняются все
	k.save(t, 0, 5, rows...)

	require.Equal(t, int64(5), k.countTx(t))
	require.Equal(t, int64(5), k.countEvents(t))
	require.Equal(t, int64(50000000-3*12000-350050), k.sum(t))
}

func TestKaspiDB_OverlappingPeriods(t *testing.T) {
	k := newKaspiEnv(t)
	k.save(t, 3, 0, kaspiShop, kaspiRide, kaspiRide)              // декабрь
	k.save(t, 1, 3, kaspiShop, kaspiRide, kaspiRide, kaspiSalary) // ноябрь и декабрь
	require.Equal(t, int64(4), k.countTx(t))
}

func TestKaspiDB_MiddayThenEvening(t *testing.T) {
	k := newKaspiEnv(t)
	pending := kaspiShop
	pending.Pending = true

	got := k.save(t, 2, 0, pending, kaspiRide, kaspiRide)
	require.Equal(t, 1, got.Pending)

	// К вечеру банк подтвердил покупку, и появилась ещё одна поездка.
	k.save(t, 2, 2, kaspiShop, kaspiRide, kaspiRide, kaspiRide)
	require.Equal(t, int64(4), k.countTx(t))
	require.Equal(t, int64(-3*12000-350050), k.sum(t))
}

func TestKaspiDB_ReuploadAfterCategoryChange(t *testing.T) {
	k := newKaspiEnv(t)
	k.save(t, 2, 0, kaspiShop, kaspiRide)
	require.NoError(t, k.db.Exec(
		"UPDATE transactions SET category_id = (SELECT id FROM categories WHERE name = 'Food')").Error)

	k.save(t, 0, 2, kaspiShop, kaspiRide)

	var food int64
	require.NoError(t, k.db.Raw("SELECT COUNT(*) FROM transactions t JOIN categories c ON c.id = t.category_id "+
		"WHERE c.name = 'Food'").Scan(&food).Error)
	require.Equal(t, int64(2), food) // выбор пользователя не затёрт
}

func TestKaspiDB_DryRunMarksDuplicates(t *testing.T) {
	k := newKaspiEnv(t)
	k.save(t, 1, 0, kaspiRide)

	r := k.uploadKaspi(t, k.token, "?dry_run=true", k.account, testutil.KaspiStatementOf(kaspiRide, kaspiRide))
	require.Equal(t, http.StatusOK, r.status, string(r.body))
	ops := decode[importerschema.KaspiPreviewResponse](t, r.body).Operations
	require.Len(t, ops, 2)
	require.False(t, ops[0].Duplicate) // верхняя строка новее
	require.True(t, ops[1].Duplicate)
}

func TestKaspiDB_TotalsMismatchSavesNothing(t *testing.T) {
	k := newKaspiEnv(t)
	pages := testutil.KaspiStatement()
	pages[1].Texts[2].Text = "- 119,00 ₸" // сумма операции не та, что в итогах
	r := k.uploadKaspi(t, k.token, "?dry_run=false", k.account, testutil.BuildPDF(pages))
	require.Equal(t, http.StatusBadRequest, r.status, string(r.body))
	require.Equal(t, "kaspi_totals_mismatch", decode[errResp](t, r.body).Error.Code)
	require.Zero(t, k.countTx(t))
}

func TestKaspiDB_DefaultCategoryOfWrongKind(t *testing.T) {
	k := newKaspiEnv(t)
	r := k.call(t, "POST", "/categories", k.token, nil, map[string]any{"name": "Без категории", "kind": "income"})
	require.Equal(t, http.StatusCreated, r.status, string(r.body))
	r = k.uploadKaspi(t, k.token, "?dry_run=false", k.account, testutil.KaspiStatementOf(kaspiRide))
	require.Equal(t, http.StatusConflict, r.status, string(r.body))
	require.Zero(t, k.countTx(t))
}

// Несколько импортов сразу: категории создаются один раз, пачки пересекаются, дублей нет.
func TestKaspiDB_ConcurrentImports(t *testing.T) {
	k := newKaspiEnv(t)
	rows := make([]testutil.KaspiRow, 230) // пачка в тестах 50, поэтому пачек несколько
	for i := range rows {
		rows[i] = kaspiRide
		rows[i].Amount = -int64(i%7+1) * 100
		rows[i].Details = []string{"KFC", "Magnum", "Onay", "Вузы и колледжи", "Автобус"}[i%5]
	}

	const n = 6
	var wg sync.WaitGroup
	results := make([]resp, n)
	errs := make([]error, n)
	for i := range n {
		// Файлы разной длины, чтобы границы пачек не совпадали.
		file := testutil.KaspiStatementOf(rows[i*3:]...)
		wg.Go(func() { results[i], errs[i] = k.postKaspi(k.token, "?dry_run=false", k.account, file) })
	}
	wg.Wait()

	total := 0
	for i, r := range results {
		require.NoError(t, errs[i])
		require.Equal(t, http.StatusOK, r.status, string(r.body))
		total += decode[importerschema.KaspiImportResponse](t, r.body).Imported
	}
	require.Equal(t, len(rows), total)
	require.Equal(t, int64(len(rows)), k.countTx(t))
}

func (k kaspiEnv) categoryOf(t *testing.T, description string) string {
	t.Helper()
	var name string
	require.NoError(t, k.db.Raw("SELECT DISTINCT c.name FROM transactions t JOIN categories c ON c.id = t.category_id "+
		"AND c.kind = t.kind AND c.user_id = t.user_id WHERE t.description = ?", description).Scan(&name).Error)
	return name
}

func TestKaspiDB_Categories(t *testing.T) {
	k := newKaspiEnv(t)
	stranger := k.newUser(t, "kaspi-stranger@example.com")
	// Правило чужого пользователя для того же магазина не должно сработать.
	addRule := func(categoryOwner, key string) {
		require.NoError(t, k.db.Exec(`INSERT INTO category_rules (user_id, merchant_key, kind, category_id)
			SELECT u.id, ?, c.kind, c.id FROM users u JOIN categories c ON c.user_id = u.id
			WHERE u.email = ? AND c.name = 'Food'`, key, categoryOwner).Error)
	}
	addRule("kaspi@example.com", "магазин ромашка")
	addRule("kaspi-stranger@example.com", "автобус")
	require.NotZero(t, stranger.categoryID)

	kfc := testutil.KaspiRow{Date: "02.12.26", Amount: -459000, Details: "KFC"}
	rows := []testutil.KaspiRow{kfc, kaspiShop, kaspiRide, kaspiSalary}

	r := k.uploadKaspi(t, k.token, "?dry_run=true", k.account, testutil.KaspiStatementOf(rows...))
	require.Equal(t, http.StatusOK, r.status, string(r.body))
	want := []string{"Кафе и рестораны", "Food", "Без категории", "Зарплата"}
	for i, op := range decode[importerschema.KaspiPreviewResponse](t, r.body).Operations {
		require.Equal(t, want[i], op.Category)
	}

	require.Equal(t, 1, k.save(t, 4, 0, rows...).Uncategorized)
	for i, row := range rows {
		require.Equal(t, want[i], k.categoryOf(t, row.Details)) // сохранилось то же, что показал dry_run
	}

	require.Zero(t, k.save(t, 0, 4, rows...).Uncategorized) // дубли не считаем
}

// Одна выписка на трёх языках: категории одинаковые, повторная загрузка на другом языке даёт дубли.
func TestKaspiDB_LanguagesAreDuplicates(t *testing.T) {
	k := newKaspiEnv(t)
	want := []string{"Транспорт", "Образование", "Наличные", "Переводы", "Кредиты", "Зарплата"}
	for i, lang := range []string{"kk", "ru", "en"} {
		file := testutil.KaspiStatementIn(lang)
		r := k.uploadKaspi(t, k.token, "?dry_run=true", k.account, file)
		require.Equal(t, http.StatusOK, r.status, string(r.body))
		ops := decode[importerschema.KaspiPreviewResponse](t, r.body).Operations
		require.Len(t, ops, len(want))
		for j, op := range ops {
			require.Equal(t, want[j], op.Category, lang)
			require.Equal(t, i > 0, op.Duplicate, lang)
		}

		r = k.uploadKaspi(t, k.token, "?dry_run=false", k.account, file)
		require.Equal(t, http.StatusOK, r.status, string(r.body))
		got := decode[importerschema.KaspiImportResponse](t, r.body)
		if i == 0 {
			require.Equal(t, len(want), got.Imported)
		} else {
			require.Zero(t, got.Imported, lang)
			require.Equal(t, len(want), got.Duplicates, lang)
		}
	}

	require.Equal(t, int64(len(want)), k.countTx(t))
}
