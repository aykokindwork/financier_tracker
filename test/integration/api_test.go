//go:build integration

package integration_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/aykokindwork/financier_tracker/internal/features"
	accountrepository "github.com/aykokindwork/financier_tracker/internal/features/account/repository"
	accountservice "github.com/aykokindwork/financier_tracker/internal/features/account/service"
	authrepository "github.com/aykokindwork/financier_tracker/internal/features/auth/repository"
	authservice "github.com/aykokindwork/financier_tracker/internal/features/auth/service"
	budgetrepository "github.com/aykokindwork/financier_tracker/internal/features/budget/repository"
	budgetservice "github.com/aykokindwork/financier_tracker/internal/features/budget/service"
	categoryrepository "github.com/aykokindwork/financier_tracker/internal/features/category/repository"
	categoryservice "github.com/aykokindwork/financier_tracker/internal/features/category/service"
	importerservice "github.com/aykokindwork/financier_tracker/internal/features/importer/service"
	reportrepository "github.com/aykokindwork/financier_tracker/internal/features/report/repository"
	reportservice "github.com/aykokindwork/financier_tracker/internal/features/report/service"
	transactiondelivery "github.com/aykokindwork/financier_tracker/internal/features/transaction/delivery"
	transactionmodel "github.com/aykokindwork/financier_tracker/internal/features/transaction/model"
	transactionrepository "github.com/aykokindwork/financier_tracker/internal/features/transaction/repository"
	transactionservice "github.com/aykokindwork/financier_tracker/internal/features/transaction/service"
	"github.com/aykokindwork/financier_tracker/internal/integration/rates"
	"github.com/aykokindwork/financier_tracker/internal/platform/app/apperr"
	"github.com/aykokindwork/financier_tracker/internal/platform/storage/filestore"
	"github.com/aykokindwork/financier_tracker/internal/platform/testutil"
	"github.com/aykokindwork/financier_tracker/internal/platform/web/httpx"
)

type env struct {
	srv   *httptest.Server
	db    *gorm.DB
	rates *testRates
	files *testFiles
}

type resp struct {
	status int
	header http.Header
	body   []byte
}

type user struct {
	email      string
	token      string
	accountID  int64
	categoryID int64
}

type txResp struct {
	ID int64 `json:"id"`
}

type errResp struct {
	Error struct {
		Code string `json:"code"`
	} `json:"error"`
}

// testFiles это настоящее хранилище, которое тест может заставить отказать.
type testFiles struct {
	transactiondelivery.FileStore
	err error
}

func (f *testFiles) Save(ctx context.Context, userID int64, write func(io.Writer) error) (filestore.File, error) {
	if f.err != nil {
		return nil, f.err
	}

	return f.FileStore.Save(ctx, userID, write)
}

// testRate это текущий курс. Настоящий клиент проверяют в пакете rates.
type testRate struct{}

func (testRate) Rate(_ context.Context, from, _ string) (string, error) {
	switch from {
	case "USD":
		return "459.23", nil
	case "XXX":
		return "", apperr.ErrRateUnknown
	default:
		return "", apperr.ErrRateUnavailable
	}
}

func newEnv(t *testing.T, mw ...gin.HandlerFunc) *env {
	t.Helper()
	return newEnvTTL(t, time.Hour, 30*24*time.Hour, mw...)
}

// newEnvTTL задаёт сроки токенов.
func newEnvTTL(t *testing.T, accessTTL, refreshTTL time.Duration, mw ...gin.HandlerFunc) *env {
	t.Helper()
	gin.SetMode(gin.TestMode)
	gdb, sqlDB := testutil.OpenTestDB(t)

	accountRepo := accountrepository.NewAccountRepository(gdb)
	categoryRepo := categoryrepository.NewCategoryRepository(gdb)
	txRepo := transactionrepository.NewTransactionRepository(gdb)

	monthRates := &testRates{}
	files := &testFiles{FileStore: filestore.NewDisk(filestore.DefaultLimits())}
	engine := httpx.NewEngine(append(mw, contract(t))...)
	features.Register(engine, features.Handler{
		DB:             sqlDB,
		Auth:           authservice.NewAuthService(authrepository.NewUserRepository(gdb), "integration-test-secret", accessTTL, refreshTTL),
		Accounts:       accountservice.NewAccountService(accountRepo),
		Categories:     categoryservice.NewCategoryService(categoryRepo),
		Budgets:        budgetservice.NewBudgetService(budgetrepository.NewBudgetRepository(gdb), categoryRepo),
		BudgetAlerts:   budgetservice.NewAlertService(budgetrepository.NewAlertRepository(gdb)),
		Transactions:   transactionservice.NewTransactionService(txRepo, accountRepo, categoryRepo, rates.NewBooks(monthRates)),
		ExportFiles:    files,
		Import:         importerservice.NewImportService(txRepo, accountRepo, categoryRepo, 50, 4),
		KaspiImport:    importerservice.NewKaspiImportService(txRepo, accountRepo, categoryRepo, categoryrepository.NewCategoryRuleRepository(gdb), 50, 4),
		ImportMaxBytes: 1 << 20,
		Reports:        reportservice.NewReportService(reportrepository.NewReportRepository(gdb)),
		Rates:          testRate{},
		Summary:        reportservice.NewSummaryService(reportrepository.NewReportRepository(gdb), rates.NewBooks(monthRates)),
	})

	srv := httptest.NewServer(engine)
	t.Cleanup(srv.Close)
	return &env{
		srv:   srv,
		db:    gdb,
		rates: monthRates,
		files: files,
	}
}

// doRequest без require: его можно звать из горутин (FailNow из чужой горутины недопустим).
func (e *env) doRequest(method, path, token string, headers map[string]string, body any) (resp, error) {
	var rdr io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return resp{}, err
		}

		rdr = bytes.NewReader(b)
	}

	req, err := http.NewRequest(method, e.srv.URL+path, rdr)
	if err != nil {
		return resp{}, err
	}

	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}

	for k, v := range headers {
		req.Header.Set(k, v)
	}

	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return resp{}, err
	}
	defer res.Body.Close()
	b, err := io.ReadAll(res.Body)
	return resp{
		status: res.StatusCode,
		header: res.Header,
		body:   b,
	}, err
}

func (e *env) call(t *testing.T, method, path, token string, headers map[string]string, body any) resp {
	t.Helper()
	r, err := e.doRequest(method, path, token, headers, body)
	require.NoError(t, err)
	return r
}

func decode[T any](t *testing.T, b []byte) T {
	t.Helper()
	var v T
	require.NoError(t, json.Unmarshal(b, &v), string(b))
	return v
}

func (e *env) newUser(t *testing.T, email string) user {
	t.Helper()
	creds := map[string]any{
		"email":    email,
		"password": "password123",
	}

	r := e.call(t, "POST", "/auth/register", "", nil, creds)
	require.Equal(t, http.StatusCreated, r.status, string(r.body))
	r = e.call(t, "POST", "/auth/login", "", nil, creds)
	require.Equal(t, http.StatusOK, r.status, string(r.body))
	token := decode[struct {
		AccessToken string `json:"access_token"`
	}](t, r.body).AccessToken

	r = e.call(t, "POST", "/accounts", token, nil, map[string]any{
		"name":     "Card",
		"currency": "USD",
	})
	require.Equal(t, http.StatusCreated, r.status, string(r.body))
	acc := decode[txResp](t, r.body)

	r = e.call(t, "POST", "/categories", token, nil, map[string]any{
		"name": "Food",
		"kind": "expense",
	})
	require.Equal(t, http.StatusCreated, r.status, string(r.body))
	cat := decode[txResp](t, r.body)

	return user{
		email:      email,
		token:      token,
		accountID:  acc.ID,
		categoryID: cat.ID,
	}
}

func txBody(u user, amount int64) map[string]any {
	return map[string]any{
		"account_id":  u.accountID,
		"category_id": u.categoryID,
		"amount":      amount,
		"occurred_at": "2026-12-20T10:00:00Z", // фиксирована, чтобы одинаковое тело давало одинаковый хеш
		"description": "milk",
	}
}

func idem(key string) map[string]string {
	return map[string]string{"Idempotency-Key": key}
}

func (e *env) countByKey(t *testing.T, key string) int64 {
	t.Helper()
	var n int64
	require.NoError(t, e.db.Model(&transactionmodel.Transaction{}).Where("idempotency_key = ?", key).Count(&n).Error)
	return n
}

// runConcurrently запускает n запросов одновременно (общий «стартовый выстрел»).
func runConcurrently(n int, fn func(i int) (resp, error)) ([]resp, []error) {
	results := make([]resp, n)
	errs := make([]error, n)
	start := make(chan struct{})
	var wg sync.WaitGroup
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			<-start
			results[i], errs[i] = fn(i) // каждая горутина пишет только в свою ячейку
		}(i)
	}

	close(start)
	wg.Wait()
	return results, errs
}

func TestIdempotency_SequentialReplay(t *testing.T) {
	e := newEnv(t)
	u := e.newUser(t, "a@b.com")

	first := e.call(t, "POST", "/transactions", u.token, idem("k-1"), txBody(u, 1250))
	require.Equal(t, http.StatusCreated, first.status, string(first.body))
	require.Empty(t, first.header.Get("Idempotent-Replayed"))

	second := e.call(t, "POST", "/transactions", u.token, idem("k-1"), txBody(u, 1250))
	require.Equal(t, http.StatusCreated, second.status, string(second.body))
	require.Equal(t, "true", second.header.Get("Idempotent-Replayed"))
	require.Equal(t, decode[txResp](t, first.body).ID, decode[txResp](t, second.body).ID)
	require.EqualValues(t, 1, e.countByKey(t, "k-1"))
}

func TestIdempotency_SameKeyDifferentBodyIsRejected(t *testing.T) {
	e := newEnv(t)
	u := e.newUser(t, "a@b.com")

	r := e.call(t, "POST", "/transactions", u.token, idem("k-1"), txBody(u, 1250))
	require.Equal(t, http.StatusCreated, r.status)

	r = e.call(t, "POST", "/transactions", u.token, idem("k-1"), txBody(u, 9999))
	require.Equal(t, http.StatusConflict, r.status)
	require.Equal(t, "idempotency_key_reused", decode[errResp](t, r.body).Error.Code)
	require.EqualValues(t, 1, e.countByKey(t, "k-1"))
}

func TestIdempotency_KeysAreScopedPerUser(t *testing.T) {
	e := newEnv(t)
	a := e.newUser(t, "a@b.com")
	b := e.newUser(t, "b@b.com")

	ra := e.call(t, "POST", "/transactions", a.token, idem("shared"), txBody(a, 100))
	rb := e.call(t, "POST", "/transactions", b.token, idem("shared"), txBody(b, 100))

	require.Equal(t, http.StatusCreated, ra.status, string(ra.body))
	require.Equal(t, http.StatusCreated, rb.status, string(rb.body))
	require.Empty(t, rb.header.Get("Idempotent-Replayed"))
	require.NotEqual(t, decode[txResp](t, ra.body).ID, decode[txResp](t, rb.body).ID)
	require.EqualValues(t, 2, e.countByKey(t, "shared"))
}

func TestIdempotency_ConcurrentSameKey(t *testing.T) {
	e := newEnv(t)
	u := e.newUser(t, "a@b.com")
	const n = 10

	results, errs := runConcurrently(n, func(int) (resp, error) {
		return e.doRequest("POST", "/transactions", u.token, idem("concurrent-1"), txBody(u, 1250))
	})

	var created, replayed int
	ids := map[int64]struct{}{}
	for i := range results {
		require.NoError(t, errs[i])
		require.Equal(t, http.StatusCreated, results[i].status, string(results[i].body))
		if results[i].header.Get("Idempotent-Replayed") == "true" {
			replayed++
		} else {
			created++
		}

		ids[decode[txResp](t, results[i].body).ID] = struct{}{}
	}

	require.Equal(t, 1, created, "ровно один запрос создаёт запись")
	require.Equal(t, n-1, replayed)
	require.Len(t, ids, 1, "все получают один и тот же id")
	require.EqualValues(t, 1, e.countByKey(t, "concurrent-1"), "в БД одна строка")
}

func TestIdempotency_ConcurrentSameKeyDifferentBodies(t *testing.T) {
	e := newEnv(t)
	u := e.newUser(t, "a@b.com")
	const n = 10

	results, errs := runConcurrently(n, func(i int) (resp, error) {
		return e.doRequest("POST", "/transactions", u.token, idem("concurrent-2"), txBody(u, int64(100+i)))
	})

	var created, reused int
	for i := range results {
		require.NoError(t, errs[i])
		switch results[i].status {
		case http.StatusCreated:
			created++
		case http.StatusConflict:
			require.Equal(t, "idempotency_key_reused", decode[errResp](t, results[i].body).Error.Code)
			reused++
		default:
			t.Fatalf("unexpected status %d: %s", results[i].status, results[i].body)
		}
	}

	require.Equal(t, 1, created)
	require.Equal(t, n-1, reused)
	require.EqualValues(t, 1, e.countByKey(t, "concurrent-2"))
}

func TestIdempotency_ConcurrentDifferentKeys(t *testing.T) {
	e := newEnv(t)
	u := e.newUser(t, "a@b.com")
	const n = 10

	results, errs := runConcurrently(n, func(i int) (resp, error) {
		return e.doRequest("POST", "/transactions", u.token, idem(fmt.Sprintf("distinct-%d", i)), txBody(u, 100))
	})

	ids := map[int64]struct{}{}
	for i := range results {
		require.NoError(t, errs[i])
		require.Equal(t, http.StatusCreated, results[i].status, string(results[i].body))
		require.Empty(t, results[i].header.Get("Idempotent-Replayed"))
		ids[decode[txResp](t, results[i].body).ID] = struct{}{}
	}

	require.Len(t, ids, n, "разные ключи дают разные записи, ничего не потерялось")
}

func TestOwnership_SQLFiltersByUser(t *testing.T) {
	e := newEnv(t)
	a := e.newUser(t, "a@b.com")
	b := e.newUser(t, "b@b.com")

	r := e.call(t, "POST", "/transactions", a.token, idem("own-1"), txBody(a, 500))
	require.Equal(t, http.StatusCreated, r.status)
	txID := decode[txResp](t, r.body).ID

	// B не видит чужое
	require.Equal(t, http.StatusNotFound, e.call(t, "GET", fmt.Sprintf("/accounts/%d", a.accountID), b.token, nil, nil).status)
	require.Equal(t, http.StatusNotFound, e.call(t, "GET", fmt.Sprintf("/transactions/%d", txID), b.token, nil, nil).status)
	list := e.call(t, "GET", "/transactions", b.token, nil, nil)
	require.Equal(t, http.StatusOK, list.status)
	require.JSONEq(t, `[]`, string(list.body))

	// B не может писать в чужой счёт
	r = e.call(t, "POST", "/transactions", b.token, idem("own-2"),
		map[string]any{
			"account_id":  a.accountID,
			"category_id": b.categoryID,
			"amount":      100,
		})
	require.Equal(t, http.StatusNotFound, r.status)
	require.Equal(t, "account_not_found", decode[errResp](t, r.body).Error.Code)

	// A своё видит
	require.Equal(t, http.StatusOK, e.call(t, "GET", fmt.Sprintf("/transactions/%d", txID), a.token, nil, nil).status)
}
