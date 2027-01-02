//go:build integration

package integration_test

import (
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func requireRefreshCookie(t *testing.T, r resp, maxAge int) *http.Cookie {
	t.Helper()
	c, err := refreshCookieOf(r)
	require.NoError(t, err)
	require.True(t, c.HttpOnly && c.Secure, c.Raw)
	require.Equal(t, http.SameSiteStrictMode, c.SameSite)
	require.Equal(t, "/", c.Path) // этого и пустого Domain требует приставка __Host-
	require.Empty(t, c.Domain)
	require.Equal(t, maxAge, c.MaxAge)
	return c
}

// Refresh-токен виден только в cookie: вход и обновление ставят её, выход и удаление аккаунта стирают.
func TestCookieDB_Life(t *testing.T) {
	e := newEnvTTL(t, time.Minute, 2*time.Hour)
	e.newUser(t, "anya@test.io")
	login := map[string]any{"email": "anya@test.io", "password": "password123"}

	in := e.call(t, "POST", "/auth/login", "", nil, login)
	require.Equal(t, 200, in.status)
	first := requireRefreshCookie(t, in, 7200)
	require.NotContains(t, string(in.body), first.Value)
	require.NotContains(t, string(in.body), "refresh")

	again, err := e.tryRefresh(first.Value)
	require.NoError(t, err)
	require.Equal(t, 200, again.status)
	second := requireRefreshCookie(t, again, 7200)
	require.NotEqual(t, first.Value, second.Value)
	require.NotContains(t, string(again.body), second.Value)

	out := e.call(t, "POST", "/auth/logout", mustTokens(t, again).Access, nil, nil)
	require.Equal(t, 204, out.status)
	require.Empty(t, requireRefreshCookie(t, out, -1).Value)

	gone := e.deleteAccount(t, e.enter(t, "anya@test.io", "password123").Access, "password123")
	require.Equal(t, 204, gone.status)
	require.Empty(t, requireRefreshCookie(t, gone, -1).Value)
}

// Неудачный вход и неудачное обновление cookie не трогают.
func TestCookieDB_FailureKeepsCookie(t *testing.T) {
	e := newEnv(t)
	e.newUser(t, "anya@test.io")
	wrong := map[string]any{"email": "anya@test.io", "password": "wrong-password"}
	e.requireCode(t, e.call(t, "POST", "/auth/login", "", nil, wrong), 401, "invalid_credentials")
	require.Empty(t, e.call(t, "POST", "/auth/login", "", nil, wrong).header.Values("Set-Cookie"))
	r, err := e.tryRefresh("garbage")
	require.NoError(t, err)
	require.Empty(t, r.header.Values("Set-Cookie"))
}

// Заголовки такие, какие ставит браузер: подделать их код страницы не может.
func TestCookieDB_OtherSites(t *testing.T) {
	e := newEnv(t)
	e.newUser(t, "anya@test.io")
	login := map[string]any{"email": "anya@test.io", "password": "password123"}
	for name, tc := range map[string]struct {
		headers map[string]string
		ok      bool
	}{
		"own page":                {map[string]string{"Sec-Fetch-Site": "same-origin", "Origin": "https://finance.test"}, true},
		"not a browser":           {nil, true},
		"old browser, own page":   {map[string]string{"Origin": e.srv.URL}, true},
		"other site":              {map[string]string{"Sec-Fetch-Site": "cross-site", "Origin": "https://evil.test"}, false},
		"other subdomain":         {map[string]string{"Sec-Fetch-Site": "same-site", "Origin": "https://blog.finance.test"}, false},
		"old browser, other site": {map[string]string{"Origin": "https://evil.test"}, false},
		"form without origin":     {map[string]string{"Origin": "null"}, false},
	} {
		t.Run(name, func(t *testing.T) {
			saved := e.enter(t, "anya@test.io", "password123").Refresh
			refresh := map[string]string{"Cookie": refreshCookie + "=" + saved}
			for k, v := range tc.headers {
				refresh[k] = v
			}

			for _, r := range []resp{
				e.call(t, "POST", "/auth/login", "", tc.headers, login),
				e.call(t, "POST", "/auth/refresh", "", refresh, nil),
			} {
				if tc.ok {
					require.Equal(t, 200, r.status, string(r.body))
					continue
				}

				e.requireCode(t, r, 403, "cross_origin")
				require.Empty(t, r.header.Values("Set-Cookie"))
			}

			if !tc.ok {
				e.refresh(t, saved) // чужой запрос не потратил токен
			}
		})
	}
}
