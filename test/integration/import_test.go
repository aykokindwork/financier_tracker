//go:build integration

package integration_test

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	importerschema "github.com/aykokindwork/financier_tracker/internal/features/importer/schema"
	transactionmodel "github.com/aykokindwork/financier_tracker/internal/features/transaction/model"
)

func csvOf(rows []string) string {
	return "occurred_at,account,category,amount,description\n" + strings.Join(rows, "\n") + "\n"
}

func importRows(n int) []string {
	rows := make([]string, n)
	for i := range rows {
		rows[i] = fmt.Sprintf("2026-12-20,Card,Food,%d,row %d", i+1, i)
	}

	return rows
}

func (e *env) uploadRequest(ctx context.Context, token, key, file string) (*http.Request, error) {
	var body bytes.Buffer
	w := multipart.NewWriter(&body)
	part, err := w.CreateFormFile("file", "import.csv")
	if err != nil {
		return nil, err
	}

	if _, err := io.WriteString(part, file); err != nil {
		return nil, err
	}

	if err := w.Close(); err != nil {
		return nil, err
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, e.srv.URL+"/transactions/import", &body)
	if err != nil {
		return nil, err
	}

	req.Header.Set("Content-Type", w.FormDataContentType())
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Idempotency-Key", key)
	return req, nil
}

// upload без require: вызывается и из горутин.
func (e *env) upload(token, key, file string) (resp, error) {
	req, err := e.uploadRequest(context.Background(), token, key, file)
	if err != nil {
		return resp{}, err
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

func (e *env) importOK(t *testing.T, token, key, file string) importerschema.ImportResponse {
	t.Helper()
	r, err := e.upload(token, key, file)
	require.NoError(t, err)
	require.Equal(t, http.StatusOK, r.status, string(r.body))
	return decode[importerschema.ImportResponse](t, r.body)
}

func (e *env) countTx(t *testing.T) int64 {
	t.Helper()
	var n int64
	require.NoError(t, e.db.Model(&transactionmodel.Transaction{}).Count(&n).Error)
	return n
}

func (e *env) amountOf(t *testing.T, description string) int64 {
	t.Helper()
	var tx transactionmodel.Transaction
	require.NoError(t, e.db.Where("description = ?", description).First(&tx).Error)
	return int64(tx.Amount)
}

func TestImportDB_MixedRows(t *testing.T) {
	e := newEnv(t)
	u := e.newUser(t, "a@b.com")

	rep := e.importOK(t, u.token, "imp-1", csvOf([]string{
		"2026-12-20,Card,Food,12.50,milk",
		"2026-12-20,Card,Food,abc,x",
		"2026-12-20,Card,Taxi,5,x",
		"2026-12-20,Wallet,Food,5,x",
		"2026-12-20,Card,Food,1,bread",
	}))

	require.Equal(t, 5, rep.TotalRows)
	require.Equal(t, 2, rep.Imported)
	require.Equal(t, 3, rep.Failed)
	require.Len(t, rep.Errors, 3)
	for i, code := range []string{"invalid_amount", "unknown_category", "unknown_account"} {
		require.Equal(t, i+3, rep.Errors[i].Line)
		require.Equal(t, code, rep.Errors[i].Code)
	}

	require.EqualValues(t, 2, e.countTx(t))
	require.EqualValues(t, 1250, e.amountOf(t, "milk"))
}

func TestImportDB_Reupload(t *testing.T) {
	e := newEnv(t)
	u := e.newUser(t, "a@b.com")
	file := csvOf(importRows(500))

	require.Equal(t, 500, e.importOK(t, u.token, "imp-1", file).Imported)
	rep := e.importOK(t, u.token, "imp-1", file)

	require.Zero(t, rep.Imported)
	require.Equal(t, 500, rep.Duplicates)
	require.EqualValues(t, 500, e.countTx(t))
}

func TestImportDB_SameKeyChangedRow(t *testing.T) {
	e := newEnv(t)
	u := e.newUser(t, "a@b.com")
	rows := importRows(100)
	e.importOK(t, u.token, "imp-1", csvOf(rows))

	rows[3] = "2026-12-20,Card,Food,999,row 3"
	rep := e.importOK(t, u.token, "imp-1", csvOf(rows))

	require.Equal(t, 99, rep.Duplicates)
	require.Equal(t, 1, rep.Failed)
	require.Equal(t, 5, rep.Errors[0].Line)
	require.Equal(t, "idempotency_key_reused", rep.Errors[0].Code)
	require.EqualValues(t, 100, e.countTx(t))
	require.EqualValues(t, 400, e.amountOf(t, "row 3"))
}

func TestImportDB_ConcurrentSameFile(t *testing.T) {
	e := newEnv(t)
	u := e.newUser(t, "a@b.com")
	file := csvOf(importRows(500))

	results, errs := runConcurrently(5, func(int) (resp, error) {
		return e.upload(u.token, "imp-1", file)
	})

	var imported, duplicates int
	for i := range results {
		require.NoError(t, errs[i])
		require.Equal(t, http.StatusOK, results[i].status, string(results[i].body))
		rep := decode[importerschema.ImportResponse](t, results[i].body)
		require.Zero(t, rep.Failed)
		imported += rep.Imported
		duplicates += rep.Duplicates
	}

	require.Equal(t, 500, imported)
	require.Equal(t, 2000, duplicates)
	require.EqualValues(t, 500, e.countTx(t))
}

func TestImportDB_ClientCancelStopsQueries(t *testing.T) {
	e := newEnv(t)
	u := e.newUser(t, "a@b.com")
	file := csvOf(importRows(500))

	lock := e.db.Begin()
	require.NoError(t, lock.Error)
	defer lock.Rollback()
	require.NoError(t, lock.Exec("LOCK TABLE transactions IN EXCLUSIVE MODE").Error)

	// Сколько вставок сейчас ждут блокировку.
	waiting := func() int64 {
		var n int64
		err := e.db.Raw(`SELECT count(*) FROM pg_stat_activity
			WHERE datname = current_database() AND wait_event_type = 'Lock'
			AND query LIKE 'WITH ins AS (INSERT INTO transactions%'`).Scan(&n).Error
		if err != nil {
			return -1
		}

		return n
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	req, err := e.uploadRequest(ctx, u.token, "imp-1", file)
	require.NoError(t, err)
	done := make(chan error, 1)
	go func() {
		res, err := http.DefaultClient.Do(req)
		if err == nil {
			res.Body.Close()
		}

		done <- err
	}()

	require.Eventually(t, func() bool { return waiting() > 0 }, 5*time.Second, 20*time.Millisecond)
	cancel()
	require.ErrorIs(t, <-done, context.Canceled)
	require.Eventually(t, func() bool { return waiting() == 0 }, 5*time.Second, 20*time.Millisecond)

	require.NoError(t, lock.Rollback().Error)
	require.Zero(t, e.countTx(t))
	require.Equal(t, 500, e.importOK(t, u.token, "imp-1", file).Imported)
}
