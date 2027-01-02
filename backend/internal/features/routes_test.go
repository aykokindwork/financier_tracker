package features

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	accountdelivery "github.com/aykokindwork/financier_tracker/internal/features/account/delivery"
	accountmodel "github.com/aykokindwork/financier_tracker/internal/features/account/model"
	authdelivery "github.com/aykokindwork/financier_tracker/internal/features/auth/delivery"
	authmodel "github.com/aykokindwork/financier_tracker/internal/features/auth/model"
	importermodel "github.com/aykokindwork/financier_tracker/internal/features/importer/model"
	"github.com/aykokindwork/financier_tracker/internal/platform/app/apperr"
	"github.com/aykokindwork/financier_tracker/internal/platform/web/httpx"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func init() {
	gin.SetMode(gin.TestMode)
}

type okPinger struct{}

func (okPinger) PingContext(context.Context) error {
	return nil
}

type failPinger struct{}

func (failPinger) PingContext(context.Context) error {
	return errors.New("down")
}

type fakeAuth struct {
	registerErr error
	loginErr    error
}

func (f fakeAuth) Register(_ context.Context, email, _ string) (authmodel.User, error) {
	if f.registerErr != nil {
		return authmodel.User{}, f.registerErr
	}

	return authmodel.User{
		ID:    1,
		Email: email,
	}, nil
}

func (f fakeAuth) Login(context.Context, string, string, string) (authmodel.Tokens, error) {
	if f.loginErr != nil {
		return authmodel.Tokens{}, f.loginErr
	}

	return authmodel.Tokens{Access: "good"}, nil
}

func (fakeAuth) Refresh(context.Context, string) (authmodel.Tokens, error) {
	return authmodel.Tokens{}, nil
}

func (fakeAuth) Authenticate(_ context.Context, token string) (int64, string, error) {
	switch token {
	case "good":
		return 42, "session", nil
	case "db down":
		return 0, "", apperr.ErrStorageUnavailable
	default:
		return 0, "", apperr.ErrUnauthorized
	}
}

func (fakeAuth) ForgotPassword(context.Context, string, string) error { return nil }

func (fakeAuth) ResetPassword(context.Context, string, string, string) error { return nil }

func (fakeAuth) Logout(context.Context, string) error { return nil }

func (fakeAuth) DeleteAccount(context.Context, string, int64, string) error { return nil }

func (fakeAuth) ChangePassword(context.Context, string, int64, string, string, string) error {
	return nil
}

type fakeAccounts struct{ gotUserID int64 }

func (f *fakeAccounts) Create(context.Context, int64, string, string) (accountmodel.Account, error) {
	return accountmodel.Account{}, nil
}

func (f *fakeAccounts) List(_ context.Context, userID int64) ([]accountmodel.AccountBalance, error) {
	f.gotUserID = userID
	return nil, nil
}

func (f *fakeAccounts) Get(context.Context, int64, int64) (accountmodel.AccountBalance, error) {
	return accountmodel.AccountBalance{}, apperr.ErrNotFound
}

func (f *fakeAccounts) SetOpening(context.Context, int64, int64, int64, time.Time) (accountmodel.AccountBalance, error) {
	return accountmodel.AccountBalance{}, apperr.ErrNotFound
}

func newTestEngine(auth authdelivery.AuthService, acc accountdelivery.AccountService) *gin.Engine {
	r := httpx.NewEngine()
	Register(r, Handler{
		DB:       okPinger{},
		Auth:     auth,
		Accounts: acc,
	})
	return r
}

func do(h http.Handler, method, path, body, authHeader string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	if authHeader != "" {
		req.Header.Set("Authorization", authHeader)
	}

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func errCode(t *testing.T, rec *httptest.ResponseRecorder) string {
	t.Helper()
	var body struct {
		Error struct {
			Code string `json:"code"`
		} `json:"error"`
	}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body))
	return body.Error.Code
}

func TestRegister_ErrorMapping(t *testing.T) {
	cases := []struct {
		name   string
		err    error
		status int
		code   string
	}{
		{"success", nil, http.StatusCreated, ""},
		{"duplicate", apperr.ErrAlreadyExists, http.StatusConflict, "already_exists"},
		{"wrapped duplicate", fmt.Errorf("create user: %w", apperr.ErrAlreadyExists), http.StatusConflict, "already_exists"},
		{"password too long", apperr.ErrPasswordTooLong, http.StatusBadRequest, "password_too_long"},
		{"unexpected error", errors.New("db down: password=secret"), http.StatusInternalServerError, "internal"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := newTestEngine(fakeAuth{registerErr: tc.err}, &fakeAccounts{})

			rec := do(r, http.MethodPost, "/auth/register", `{"email":"a@b.com","password":"password123"}`, "")

			require.Equal(t, tc.status, rec.Code)
			if tc.code != "" {
				require.Equal(t, tc.code, errCode(t, rec))
			}

			require.NotContains(t, rec.Body.String(), "password=secret") // внутренности не утекают
			require.NotContains(t, rec.Body.String(), "password_hash")
		})
	}
}

func TestRegister_InvalidBody(t *testing.T) {
	bodies := map[string]string{
		"bad email":      `{"email":"nope","password":"password123"}`,
		"short password": `{"email":"a@b.com","password":"short"}`,
		"empty object":   `{}`,
		"malformed json": `{"email":`,
	}
	for name, body := range bodies {
		t.Run(name, func(t *testing.T) {
			r := newTestEngine(fakeAuth{}, &fakeAccounts{})

			rec := do(r, http.MethodPost, "/auth/register", body, "")

			require.Equal(t, http.StatusBadRequest, rec.Code)
			require.Equal(t, "invalid_request", errCode(t, rec))
		})
	}
}

func TestLogin_InvalidCredentials(t *testing.T) {
	r := newTestEngine(fakeAuth{loginErr: apperr.ErrInvalidCredentials}, &fakeAccounts{})

	rec := do(r, http.MethodPost, "/auth/login", `{"email":"a@b.com","password":"whatever"}`, "")

	require.Equal(t, http.StatusUnauthorized, rec.Code)
	require.Equal(t, "invalid_credentials", errCode(t, rec))
}

func TestAuthMiddleware(t *testing.T) {
	cases := []struct {
		name   string
		header string
		status int
	}{
		{"no header", "", http.StatusUnauthorized},
		{"wrong scheme", "Token good", http.StatusUnauthorized},
		{"empty bearer", "Bearer ", http.StatusUnauthorized},
		{"garbage token", "Bearer garbage", http.StatusUnauthorized},
		{"cannot check", "Bearer db down", http.StatusServiceUnavailable},
		{"valid token", "Bearer good", http.StatusOK},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			acc := &fakeAccounts{}
			r := newTestEngine(fakeAuth{}, acc)

			rec := do(r, http.MethodGet, "/accounts", "", tc.header)

			require.Equal(t, tc.status, rec.Code)
			if tc.status != http.StatusOK {
				require.Equal(t, tc.status == http.StatusUnauthorized, errCode(t, rec) == "unauthorized")
				require.Zero(t, acc.gotUserID) // до хендлера запрос не дошёл
			} else {
				require.Equal(t, int64(42), acc.gotUserID) // user_id взят из токена
				require.JSONEq(t, `[]`, rec.Body.String()) // пустой список = [], а не null
			}
		})
	}
}

func TestAccountGet_ForeignResourceIs404(t *testing.T) {
	r := newTestEngine(fakeAuth{}, &fakeAccounts{})

	rec := do(r, http.MethodGet, "/accounts/1", "", "Bearer good")
	require.Equal(t, http.StatusNotFound, rec.Code)
	require.Equal(t, "not_found", errCode(t, rec))

	rec = do(r, http.MethodGet, "/accounts/abc", "", "Bearer good")
	require.Equal(t, http.StatusBadRequest, rec.Code)
}

func TestHealthz(t *testing.T) {
	ok := httpx.NewEngine()
	Register(ok, Handler{
		DB:   okPinger{},
		Auth: fakeAuth{},
	})
	require.Equal(t, http.StatusOK, do(ok, http.MethodGet, "/healthz", "", "").Code)

	down := httpx.NewEngine()
	Register(down, Handler{
		DB:   failPinger{},
		Auth: fakeAuth{},
	})
	require.Equal(t, http.StatusServiceUnavailable, do(down, http.MethodGet, "/healthz", "", "").Code)
}

type stubImport struct{ called bool }

func (s *stubImport) Import(context.Context, int64, string, io.Reader) (importermodel.ImportResult, error) {
	s.called = true
	return importermodel.ImportResult{}, nil
}

func TestImport_FileTooLarge(t *testing.T) {
	var body bytes.Buffer
	w := multipart.NewWriter(&body)
	part, err := w.CreateFormFile("file", "big.csv")
	require.NoError(t, err)
	_, err = part.Write(bytes.Repeat([]byte("x"), 2048))
	require.NoError(t, err)
	require.NoError(t, w.Close())

	svc := &stubImport{}
	r := httpx.NewEngine()
	Register(r, Handler{
		DB:             okPinger{},
		Auth:           fakeAuth{},
		Import:         svc,
		ImportMaxBytes: 1024,
	})

	req := httptest.NewRequest(http.MethodPost, "/transactions/import", &body)
	req.Header.Set("Content-Type", w.FormDataContentType())
	req.Header.Set("Authorization", "Bearer good")
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)

	require.Equal(t, http.StatusRequestEntityTooLarge, rec.Code)
	require.Equal(t, "file_too_large", errCode(t, rec))
	require.False(t, svc.called)
}

func (*fakeAccounts) Rename(context.Context, int64, int64, string) (accountmodel.AccountBalance, error) {
	return accountmodel.AccountBalance{}, nil
}

func (*fakeAccounts) Delete(context.Context, int64, int64) error { return nil }
