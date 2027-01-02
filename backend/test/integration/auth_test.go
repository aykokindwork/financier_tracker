//go:build integration

package integration_test

import (
	"fmt"
	"net/http"
	"strconv"
	"testing"

	"github.com/stretchr/testify/require"
)

// Ответы должны совпадать полностью, иначе по ним видно, какие почты зарегистрированы.
func TestLogin_UnknownEmailLooksLikeWrongPassword(t *testing.T) {
	e := newEnv(t)
	e.newUser(t, "known@test.io")
	login := func(email string) resp {
		return e.call(t, http.MethodPost, "/auth/login", "", nil, map[string]any{"email": email, "password": "wrong-password"})
	}

	wrongPassword, unknownEmail := login("known@test.io"), login("unknown@test.io")
	require.Equal(t, http.StatusUnauthorized, wrongPassword.status)
	require.Equal(t, http.StatusUnauthorized, unknownEmail.status)
	require.Equal(t, "invalid_credentials", decode[errResp](t, unknownEmail.body).Error.Code)
	require.JSONEq(t, string(wrongPassword.body), string(unknownEmail.body))
}

func TestLogin_Limit(t *testing.T) {
	e := newEnv(t)
	u := e.newUser(t, "anya@test.io")
	login := func(password string, i int) resp {
		fake := map[string]string{"X-Forwarded-For": fmt.Sprintf("1.2.3.%d", i)} // подделанный адрес не помогает
		return e.call(t, http.MethodPost, "/auth/login", "", fake, map[string]any{"email": "anya@test.io", "password": password})
	}

	for i := range 5 {
		require.Equal(t, http.StatusUnauthorized, login("wrong-password", i).status)
	}

	r := login("password123", 6) // верный пароль тоже ждёт
	require.Equal(t, http.StatusTooManyRequests, r.status)
	require.Equal(t, "too_many_attempts", decode[errResp](t, r.body).Error.Code)
	wait, err := strconv.Atoi(r.header.Get("Retry-After"))
	require.NoError(t, err)
	require.InDelta(t, 180, wait, 10)

	require.Equal(t, http.StatusOK, e.call(t, http.MethodGet, "/accounts", u.token, nil, nil).status) // кто вошёл, работает дальше
}
