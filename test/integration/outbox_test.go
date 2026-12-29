//go:build integration

package integration_test

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"
)

func (e *env) countEvents(t *testing.T) int64 {
	t.Helper()
	var n int64
	require.NoError(t, e.db.Raw("SELECT count(*) FROM outbox_events").Scan(&n).Error)
	return n
}

func TestOutboxDB_OneEventPerTransaction(t *testing.T) {
	e := newEnv(t)
	u := e.newUser(t, "a@b.com")

	for range 2 {
		r := e.call(t, "POST", "/transactions", u.token, idem("k-1"), txBody(u, 100))
		require.Equal(t, http.StatusCreated, r.status, string(r.body))
	}

	require.EqualValues(t, 1, e.countEvents(t))

	file := csvOf(importRows(3))
	e.importOK(t, u.token, "imp-1", file)
	e.importOK(t, u.token, "imp-1", file)
	require.EqualValues(t, 4, e.countEvents(t))
}

func TestOutboxDB_Atomic(t *testing.T) {
	e := newEnv(t)
	u := e.newUser(t, "a@b.com")
	require.NoError(t, e.db.Exec("ALTER TABLE outbox_events ADD CONSTRAINT boom CHECK (false) NOT VALID").Error)
	t.Cleanup(func() { e.db.Exec("ALTER TABLE outbox_events DROP CONSTRAINT boom") })

	r := e.call(t, "POST", "/transactions", u.token, idem("k-1"), txBody(u, 100))
	require.Equal(t, http.StatusInternalServerError, r.status)
	require.Zero(t, e.countTx(t))
}
