//go:build integration

package integration_test

import (
	"fmt"
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestPaginationDB_Keyset(t *testing.T) {
	e := newEnv(t)
	u := e.newUser(t, "a@b.com")
	for i := range 5 { // у всех одинаковый occurred_at
		r := e.call(t, "POST", "/transactions", u.token, idem(fmt.Sprintf("k-%d", i)), txBody(u, 100))
		require.Equal(t, http.StatusCreated, r.status, string(r.body))
	}

	seen := map[int64]bool{}
	path := "/transactions?limit=2"
	for pages := 0; path != ""; pages++ {
		require.Less(t, pages, 3)
		r := e.call(t, "GET", path, u.token, nil, nil)
		require.Equal(t, http.StatusOK, r.status, string(r.body))
		for _, tx := range decode[[]txResp](t, r.body) {
			require.False(t, seen[tx.ID])
			seen[tx.ID] = true
		}

		path = ""
		if next := r.header.Get("X-Next-Cursor"); next != "" {
			path = "/transactions?limit=2&cursor=" + next
		}
	}

	require.Len(t, seen, 5)

	r := e.call(t, "GET", "/transactions?cursor=abc", u.token, nil, nil)
	require.Equal(t, http.StatusBadRequest, r.status)
	require.Equal(t, "invalid_cursor", decode[errResp](t, r.body).Error.Code)
}
