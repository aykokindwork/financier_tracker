//go:build integration

package integration_test

import (
	"net/http"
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
