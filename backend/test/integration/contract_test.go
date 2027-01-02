//go:build integration

package integration_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"math"
	"net/http"
	"os"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/getkin/kin-openapi/openapi3filter"
	"github.com/getkin/kin-openapi/routers"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"

	"github.com/aykokindwork/financier_tracker/internal/platform/app/apperr"
	"github.com/aykokindwork/financier_tracker/internal/platform/testutil"
)

// contractDoc это api/openapi.json, в котором лишние поля запрещены: так найдутся и те, что забыли описать.
var contractDoc = sync.OnceValues(func() (*openapi3.T, error) {
	raw, err := os.ReadFile("../../../api/openapi.json")
	if err != nil {
		return nil, err
	}

	var doc map[string]any
	if err := json.Unmarshal(raw, &doc); err != nil {
		return nil, err
	}

	for _, s := range doc["components"].(map[string]any)["schemas"].(map[string]any) {
		s.(map[string]any)["additionalProperties"] = false
	}

	if raw, err = json.Marshal(doc); err != nil {
		return nil, err
	}

	return openapi3.NewLoader().LoadFromData(raw)
})

var (
	pathParam = regexp.MustCompile(`:(\w+)`)
	errorCode = regexp.MustCompile(`\w+`)
)

// contract сверяет с описанием каждый запрос и ответ любого теста.
// Забытый в описании маршрут находит TestOpenAPI_Routes.
func contract(t *testing.T) gin.HandlerFunc {
	doc, err := contractDoc()
	if err != nil {
		t.Fatal(err)
	}

	return func(c *gin.Context) {
		path := pathParam.ReplaceAllString(c.FullPath(), "{$1}")
		item := doc.Paths.Value(path)
		if item == nil || item.GetOperation(c.Request.Method) == nil {
			c.Next()
			return
		}

		body, err := io.ReadAll(c.Request.Body)
		if err != nil { // клиент оборвал запрос
			c.Request.Body = io.NopCloser(io.MultiReader(bytes.NewReader(body), c.Request.Body))
			c.Next()
			return
		}

		c.Request.Body = io.NopCloser(bytes.NewReader(body))
		rec := &recorder{ResponseWriter: c.Writer}
		c.Writer = rec
		c.Next()
		if rec.Status() == 499 { // клиент ушёл, ответа никто не ждёт
			return
		}

		op := item.GetOperation(c.Request.Method)
		if err := checkContract(c, doc, item, op, path, body, rec); err != nil {
			t.Errorf("%s %s -> %d не по api/openapi.json: %v\nзапрос: %s\nответ: %s",
				c.Request.Method, c.Request.URL, rec.Status(), err, body, rec.body.Bytes())
		}
	}
}

func checkContract(
	c *gin.Context, doc *openapi3.T, item *openapi3.PathItem, op *openapi3.Operation, path string, body []byte, rec *recorder,
) error {
	req := c.Request.Clone(context.Background()) // исходный контекст мог закончиться вместе с клиентом
	req.Body = io.NopCloser(bytes.NewReader(body))
	params := map[string]string{}
	for _, p := range c.Params {
		params[p.Key] = p.Value
	}

	in := &openapi3filter.RequestValidationInput{
		Request:    req,
		PathParams: params,
		Route:      &routers.Route{Spec: doc, Path: path, PathItem: item, Method: req.Method, Operation: op},
		Options: &openapi3filter.Options{
			AuthenticationFunc:    openapi3filter.NoopAuthenticationFunc,
			IncludeResponseStatus: true, // статус, которого нет в описании, это ошибка
		},
	}

	if rec.Status() < 300 { // сервер запрос принял, значит и описание должно его разрешать
		for name := range req.URL.Query() {
			if op.Parameters.GetByInAndName("query", name) == nil {
				return &undescribed{"параметр " + name}
			}
		}

		if err := openapi3filter.ValidateRequest(context.Background(), in); err != nil {
			return err
		}
	}

	mime, _, _ := strings.Cut(rec.Header().Get("Content-Type"), ";")
	in.Options.ExcludeResponseBody = mime != "application/json" // тип проверяем ниже, а CSV не разбираем
	err := openapi3filter.ValidateResponse(context.Background(), &openapi3filter.ResponseValidationInput{
		RequestValidationInput: in,
		Status:                 rec.Status(),
		Header:                 rec.Header(),
		Body:                   io.NopCloser(bytes.NewReader(rec.body.Bytes())),
		Options:                in.Options,
	})
	if err != nil {
		return err
	}

	described := op.Responses.Status(rec.Status()).Value
	if mime != "" && described.Content[mime] == nil {
		return &undescribed{"ответ с типом " + mime}
	}

	if mime == "" && len(described.Content) > 0 {
		return &undescribed{"ответ без тела"}
	}

	var e errResp
	if json.Unmarshal(rec.body.Bytes(), &e) == nil && e.Error.Code != "" {
		if !slices.Contains(errorCode.FindAllString(*described.Description, -1), e.Error.Code) {
			return &undescribed{"код ошибки " + e.Error.Code}
		}
	}

	return nil
}

type undescribed struct{ what string }

func (e *undescribed) Error() string { return "не описано: " + e.what }

// recorder запоминает ответ, клиент получает его как обычно.
type recorder struct {
	gin.ResponseWriter
	body bytes.Buffer
}

func (r *recorder) Write(b []byte) (int, error) {
	if strings.HasPrefix(r.Header().Get("Content-Type"), "application/json") {
		r.body.Write(b)
	}

	return r.ResponseWriter.Write(b)
}

// Unwrap нужен экспорту: через него задают срок скачивания.
func (r *recorder) Unwrap() http.ResponseWriter { return r.ResponseWriter }

func (r *recorder) WriteString(s string) (int, error) { return r.Write([]byte(s)) }

var _ http.Flusher = (*recorder)(nil)

// Ответы, до которых другие тесты не доходят. Сами ответы сверяет contract.
func TestContract_Errors(t *testing.T) {
	e := newEnv(t)
	u := e.newUser(t, "contract@test.io")
	doc, err := contractDoc()
	require.NoError(t, err)
	for path, item := range doc.Paths.Map() {
		for method, op := range item.Operations() {
			url := strings.ReplaceAll(path, "{id}", "1")
			if op.Security != nil {
				e.requireCode(t, e.call(t, method, url, "", nil, nil), 401, "unauthorized")
			}

			if op.RequestBody != nil && op.RequestBody.Value.Content["application/json"] != nil {
				e.requireCode(t, e.call(t, method, url, u.token, nil, []int{}), 400, "invalid_request")
			}

			if url != path {
				e.requireCode(t, e.call(t, method, strings.ReplaceAll(path, "{id}", "abc"), u.token, nil, nil), 400, "invalid_request")
			}
		}
	}

	long := strings.Repeat("я", 40) // 80 байт
	for _, tt := range []struct {
		method, path string
		body         map[string]any
		status       int
		code         string
	}{
		{"POST", "/auth/register", map[string]any{"email": "b@test.io", "password": long}, 400, "password_too_long"},
		{"POST", "/auth/register", map[string]any{"email": u.email, "password": "password123"}, 409, "already_exists"},
		{"POST", "/auth/password", map[string]any{"current_password": "password123", "new_password": long}, 400, "password_too_long"},
		{"POST", "/accounts", map[string]any{"name": " ", "currency": "USD"}, 400, "invalid_name"},
		{"POST", "/accounts", map[string]any{"name": "Card", "currency": "USD"}, 409, "already_exists"},
		{"POST", "/categories", map[string]any{"name": " ", "kind": "income"}, 400, "invalid_name"},
		{"POST", "/categories", map[string]any{"name": "Food", "kind": "expense"}, 409, "already_exists"},
	} {
		e.requireCode(t, e.call(t, tt.method, tt.path, u.token, nil, tt.body), tt.status, tt.code)
	}

	require.Equal(t, 200, e.call(t, "GET", "/categories", u.token, nil, nil).status)

	// Перебираем пароль, пока не остановят.
	for path, body := range map[string]map[string]any{
		"/auth/password":        {"current_password": "wrong", "new_password": "password456"},
		"/auth/delete-account":  {"password": "wrong"},
		"/auth/forgot-password": {"email": "flood@test.io"},
	} {
		var r resp
		for range 100 {
			if r = e.call(t, "POST", path, u.token, nil, body); r.status == 429 {
				break
			}
		}

		e.requireCode(t, r, 429, "too_many_attempts")
		require.NotEmpty(t, r.header.Get("Retry-After"))
	}

	require.Equal(t, 200, e.call(t, "GET", "/healthz", "", nil, nil).status)
	conn, err := e.db.DB()
	require.NoError(t, err)
	require.NoError(t, conn.Close())
	require.Equal(t, 503, e.call(t, "GET", "/healthz", "", nil, nil).status)
	e.requireCode(t, e.call(t, "GET", "/accounts", u.token, nil, nil), 500, "internal")
}

func TestContract_MoneyErrors(t *testing.T) {
	e := newEnv(t)
	u := e.newUser(t, "money@test.io")
	longKey := strings.Repeat("k", 300)
	get := func(path string, status int, code string) {
		t.Helper()
		e.requireCode(t, e.call(t, "GET", path, u.token, nil, nil), status, code)
	}
	for path, code := range map[string]string{
		"/transactions?limit=abc": "invalid_request",
		"/transactions?from=2026-12-02T00:00:00Z&to=2026-12-01T00:00:00Z": "invalid_period",
		"/transactions?cursor=abc":                                              "invalid_cursor",
		"/transactions?cursor=abc&offset=1":                                     "cursor_with_offset",
		"/transactions/export?from=2026-12-01&to=2026-12-02&currency=12":        "invalid_currency",
		"/transactions/export?currency=KZT":                                     "period_required",
		"/transactions/export?from=2020-01-01&to=2026-12-02&currency=KZT":       "period_too_long",
		"/reports/categories?from=abc":                                          "invalid_request",
		"/reports/categories?from=2026-12-02T00:00:00Z&to=2026-12-01T00:00:00Z": "invalid_period",
		"/reports/monthly?month=abc":                                            "invalid_request",
		"/reports/summary?month=abc&currency=KZT":                               "invalid_request",
		"/rates?from=usd&to=KZT":                                                "invalid_rate_query",
	} {
		get(path, 400, code)
	}

	require.Equal(t, 200, e.call(t, "GET", "/rates?from=USD&to=KZT", u.token, nil, nil).status)
	get("/rates?from=XXX&to=KZT", 404, "rate_unknown_currency")
	get("/rates?from=EUR&to=KZT", 503, "rate_unavailable")

	for err, want := range map[error]struct {
		status int
		code   string
	}{apperr.ErrExportTooLarge: {400, "export_too_large"}, apperr.ErrExportBusy: {503, "export_busy"}} {
		e.files.err = err
		get("/transactions/export", want.status, want.code)
	}

	e.requireCode(t, e.call(t, "POST", "/transactions", u.token, idem("a"), txBody(u, 0)), 400, "invalid_amount")
	e.requireCode(t, e.call(t, "POST", "/transactions", u.token, nil, txBody(u, 1)), 400, "idempotency_key_required")
	e.requireCode(t, e.call(t, "POST", "/transactions", u.token, idem(longKey), txBody(u, 1)), 400, "idempotency_key_invalid")

	second := e.secondAccount(t, u, "USD")
	transfer := map[string]any{"from_account_id": u.accountID, "to_account_id": second, "amount": 5}
	e.requireCode(t, e.call(t, "POST", "/transfers", u.token, idem(longKey), transfer), 400, "idempotency_key_invalid")
	e.newCategory(t, u.token, "Переводы", "income") // перевод ждёт здесь расход
	e.requireCode(t, e.call(t, "POST", "/transfers", u.token, idem("t"), transfer), 409, "default_category_kind")

	for day, key := range map[string]string{"2026-12-01": "x", "2026-12-02": "y"} { // каждая помещается, вместе нет
		body := txBody(u, math.MaxInt64)
		body["occurred_at"] = day + "T10:00:00Z"
		require.Equal(t, 201, e.call(t, "POST", "/transactions", u.token, idem(key), body).status)
	}

	get("/reports/summary?month=2026-12&currency=USD", 400, "report_too_large")
}

func TestContract_UploadErrors(t *testing.T) {
	k := newKaspiEnv(t)
	csv := func(key, file string, status int, code string) {
		t.Helper()
		r, err := k.upload(k.token, key, file)
		require.NoError(t, err)
		k.requireCode(t, r, status, code)
	}
	big := strings.Repeat("x", 2<<20)
	csv("", csvHeader, 400, "idempotency_key_required")
	csv(strings.Repeat("k", 300), csvHeader, 400, "idempotency_key_invalid")
	csv("a", "a,b\n", 400, "csv_invalid_header")
	csv("b", strings.ReplaceAll(csvHeader, ",", ";"), 400, "csv_wrong_delimiter")
	csv("c", big, 413, "file_too_large")
	k.requireCode(t, k.call(t, "POST", "/transactions/import", k.token, idem("d"), nil), 400, "file_required")

	k.requireCode(t, k.call(t, "POST", "/transactions/import/kaspi?dry_run=true", k.token, nil, nil), 400, "file_required")
	k.requireCode(t, k.uploadKaspi(t, k.token, "?dry_run=true", k.account, []byte(big)), 413, "file_too_large")
	pages := testutil.KaspiStatement() // шапка таблицы на незнакомом языке
	for p := range pages {
		for i := range pages[p].Texts {
			if pages[p].Texts[i].Text == "Дата" {
				pages[p].Texts[i].Text = "Data"
			}
		}
	}

	k.requireCode(t, k.uploadKaspi(t, k.token, "?dry_run=true", k.account, testutil.BuildPDF(pages)), 400, "kaspi_unsupported")
}
