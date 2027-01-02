//go:build integration

package integration_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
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
)

// contractDoc это api/openapi.json, в котором лишние поля запрещены: так найдутся и те, что забыли описать.
var contractDoc = sync.OnceValues(func() (*openapi3.T, error) {
	raw, err := os.ReadFile("../../api/openapi.json")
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

// contract сверяет с описанием каждый запрос и ответ любого теста. Ещё не описанные пропускает,
// их список в internal/features/openapi_test.go.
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
	if len(described.Content) == 0 && rec.body.Len() > 0 {
		return &undescribed{"тело ответа"}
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

			if op.RequestBody != nil {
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
