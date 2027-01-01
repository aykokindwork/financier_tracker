//go:build integration

package integration_test

import (
	"bytes"
	"encoding/csv"
	"errors"
	"fmt"
	"math/rand/v2"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	reportschema "github.com/aykokindwork/financier_tracker/internal/features/report/schema"
)

const exportHeader = "date;account;currency;type;category;amount;description;transfer_account"

// export скачивает файл и разбирает его независимо от нашего кода, который его писал.
func (e *env) export(t *testing.T, token, query string) [][]string {
	t.Helper()
	r := e.call(t, "GET", "/transactions/export"+query, token, nil, nil)
	require.Equal(t, http.StatusOK, r.status, string(r.body))
	rows, err := parseExport(r)
	require.NoError(t, err)
	return rows
}

func parseExport(r resp) ([][]string, error) {
	body, ok := bytes.CutPrefix(r.body, []byte("\ufeff"+exportHeader+"\r\n"))
	if !ok {
		return nil, fmt.Errorf("нет метки или заголовка: %.100q", r.body)
	}

	if want := strconv.Itoa(len(r.body)); r.header.Get("Content-Length") != want {
		return nil, fmt.Errorf("Content-Length %q, а пришло %s", r.header.Get("Content-Length"), want)
	}

	in := csv.NewReader(bytes.NewReader(body))
	in.Comma = ';'
	in.FieldsPerRecord = 8
	return in.ReadAll()
}

func cents(s string) int64 {
	n, err := strconv.ParseInt(strings.Replace(s, ",", "", 1), 10, 64)
	if err != nil || len(s) < 4 || s[len(s)-3] != ',' {
		panic("сумма " + s)
	}

	return n
}

func TestExportDB_Content(t *testing.T) {
	e := newEnv(t)
	u, stranger := e.newUser(t, "anya@test.io"), e.newUser(t, "stranger@test.io")
	e.create(t, stranger, "чужая", 777)
	deposit := e.secondAccount(t, u, "USD")
	add := func(key, at, description string, amount int64) int64 {
		body := txBody(u, amount)
		body["occurred_at"], body["description"] = at, description
		r := e.call(t, "POST", "/transactions", u.token, idem(key), body)
		require.Equal(t, http.StatusCreated, r.status, string(r.body))
		return decode[txResp](t, r.body).ID
	}
	add("3", "2026-12-31T23:59:59Z", "последняя секунда", 1)
	add("1", "2026-12-01T00:00:00Z", `Кофе; "Бариста"`, 80050)
	add("2", "2026-12-10T12:00:00Z", "=HYPERLINK(\"http://evil\")\nвторая строка", 100)
	add("4", "2027-01-01T00:00:00Z", "", 5)
	add("0", "2026-11-30T23:59:59+00:00", "раньше", 7)
	add("tz", "2026-12-16T02:00:00+05:00", "в UTC ещё 15-е", 9)
	e.removeOK(t, u.token, add("deleted", "2026-12-15T12:00:00Z", "удалена", 999))
	e.transfer(t, u, "t", u.accountID, deposit, 5000) // 20 декабря

	rename := e.call(t, "PATCH", fmt.Sprintf("/accounts/%d", u.accountID), u.token, nil, map[string]any{"name": "@Карта"})
	require.Less(t, rename.status, 300)

	december := [][]string{
		{"2026-12-01", "'@Карта", "USD", "expense", "Food", "800,50", `Кофе; "Бариста"`, ""},
		{"2026-12-10", "'@Карта", "USD", "expense", "Food", "1,00", "'=HYPERLINK(\"http://evil\")\nвторая строка", ""},
		{"2026-12-15", "'@Карта", "USD", "expense", "Food", "0,09", "в UTC ещё 15-е", ""},
		{"2026-12-20", "'@Карта", "USD", "transfer", "", "50,00", "", "Депозит USD"},
		{"2026-12-31", "'@Карта", "USD", "expense", "Food", "0,01", "последняя секунда", ""},
	}
	before := []string{"2026-11-30", "'@Карта", "USD", "expense", "Food", "0,07", "раньше", ""}
	after := []string{"2027-01-01", "'@Карта", "USD", "expense", "Food", "0,05", "", ""}
	require.Equal(t, december, e.export(t, u.token, "?from=2026-12-01&to=2026-12-31"))
	require.Equal(t, december[:1], e.export(t, u.token, "?from=2026-12-01&to=2026-12-01"))
	require.Equal(t, append([][]string{before}, december...), e.export(t, u.token, "?to=2026-12-31"))
	require.Equal(t, append(december[:5:5], after), e.export(t, u.token, "?from=2026-12-01"))
	require.Len(t, e.export(t, u.token, ""), 7)
	require.Empty(t, e.export(t, u.token, "?from=2020-01-01&to=2020-12-31"))

	r := e.call(t, "GET", "/transactions/export", u.token, nil, nil)
	require.Equal(t, `attachment; filename="transactions.csv"`, r.header.Get("Content-Disposition"))
	require.Equal(t, "no-store", r.header.Get("Cache-Control"))
}

func TestExportDB_BadRequests(t *testing.T) {
	e := newEnv(t)
	u := e.newUser(t, "anya@test.io")
	for query, code := range map[string]string{
		"?from=2026-12-02&to=2026-12-01": "invalid_period",
		"?from=01.12.2026":               "invalid_day",
		"?to=2026-02-30":                 "invalid_day",
		"?to=2026-12-01T00:00:00Z":       "invalid_day",
	} {
		e.requireCode(t, e.call(t, "GET", "/transactions/export"+query, u.token, nil, nil), 400, code)
	}

	e.requireCode(t, e.call(t, "GET", "/transactions/export", "", nil, nil), 401, "unauthorized")
}

// Переводы в обе стороны: account это всегда откуда, transfer_account куда.
func TestExportDB_TransferDirection(t *testing.T) {
	e := newEnv(t)
	u := e.newUser(t, "anya@test.io")
	deposit := e.secondAccount(t, u, "USD")
	salary := e.newCategory(t, u.token, "Salary", "income")
	body := txBody(u, 300)
	body["category_id"] = salary
	r := e.call(t, "POST", "/transactions", u.token, idem("in"), body)
	require.Equal(t, http.StatusCreated, r.status)
	r = e.call(t, "PATCH", fmt.Sprintf("/transactions/%d", decode[txResp](t, r.body).ID), u.token, nil,
		map[string]any{"transfer_account_id": deposit}) // приход на карту оказался переводом с депозита
	require.Equal(t, http.StatusOK, r.status, string(r.body))

	e.requireBalances(t, u, map[int64]int64{u.accountID: 300, deposit: -300})
	require.Equal(t, [][]string{{"2026-12-20", "Депозит USD", "USD", "transfer", "", "3,00", "milk", "Card"}},
		e.export(t, u.token, ""))
}

// Сотни случайных операций: по файлу получаются те же балансы и отчёт, что показывает API.
func TestExportDB_MatchesBalancesAndReports(t *testing.T) {
	e := newEnv(t)
	u := e.newUser(t, "anya@test.io")
	e.newUser(t, "stranger@test.io")
	deposit := e.secondAccount(t, u, "USD")
	salary := e.newCategory(t, u.token, "Salary", "income")
	require.NoError(t, e.db.Exec(`INSERT INTO transactions (user_id, account_id, category_id, kind, amount, occurred_at, description, transfer_account_id, deleted_at)
		SELECT 1, CASE WHEN r.acc THEN ?::bigint ELSE ? END, CASE WHEN r.inc THEN ?::bigint ELSE ? END,
			CASE WHEN r.inc THEN 'income' ELSE 'expense' END, r.amount, '2026-01-01'::timestamptz + r.at * interval '365 days', 'op',
			CASE WHEN r.tr THEN CASE WHEN r.acc THEN ?::bigint ELSE ? END END, CASE WHEN r.del THEN now() END
		FROM (SELECT random() < .5 AS acc, random() < .4 AS inc, random() < .2 AS tr, random() < .1 AS del,
			(random() * 9999999)::bigint + 1 AS amount, random() AS at FROM generate_series(1, 800)) r`,
		u.accountID, deposit, salary, u.categoryID, deposit, u.accountID).Error)

	balance, totals := map[string]int64{}, map[string]int64{}
	for _, row := range e.export(t, u.token, "") {
		amount := cents(row[5])
		switch row[3] {
		case "income":
			balance[row[1]] += amount
			totals[row[4]] += amount
		case "expense":
			balance[row[1]] -= amount
			totals[row[4]] += amount
		case "transfer":
			balance[row[1]] -= amount
			balance[row[7]] += amount
		default:
			t.Fatal(row)
		}
	}

	e.requireBalances(t, u, map[int64]int64{u.accountID: balance["Card"], deposit: balance["Депозит USD"]})
	r := e.call(t, "GET", "/reports/categories", u.token, nil, nil)
	report := map[string]int64{}
	for _, c := range decode[[]reportschema.CategoryTotalResponse](t, r.body) {
		report[c.Category] = c.Total
	}

	require.Len(t, report, 2)
	require.Equal(t, report, totals)
}

func (e *env) fill(t *testing.T, u user, n int) {
	t.Helper()
	require.NoError(t, e.db.Exec(`INSERT INTO transactions (user_id, account_id, category_id, kind, amount, occurred_at, description)
		SELECT (SELECT user_id FROM accounts WHERE id = ?), ?, ?, 'expense', 100, '2026-01-01'::timestamptz + n * interval '1 minute', 'op ' || n
		FROM generate_series(1, ?) n`, u.accountID, u.accountID, u.categoryID, n).Error)
}

// Пока файл собирается, операции переезжают с начала истории в конец и обратно. Ни пропусков, ни повторов.
func TestExportDB_ConcurrentEdits(t *testing.T) {
	e := newEnv(t)
	u := e.newUser(t, "anya@test.io")
	const n = 20000
	e.fill(t, u, n)
	var stop atomic.Bool
	var edits atomic.Int32
	var wg sync.WaitGroup
	errs := make(chan error, 4)
	for range 4 {
		wg.Go(func() {
			for !stop.Load() {
				day := []string{"2025-01-01T00:00:00Z", "2027-01-01T00:00:00Z"}[rand.IntN(2)]
				r, err := e.doRequest("PATCH", fmt.Sprintf("/transactions/%d", rand.IntN(n)+1), u.token, nil, map[string]any{"occurred_at": day})
				if err != nil || r.status != http.StatusOK {
					errs <- fmt.Errorf("правка: %w %d %s", err, r.status, r.body)
					return
				}

				edits.Add(1)
			}
		})
	}

	for range 10 {
		seen := map[string]bool{}
		for _, row := range e.export(t, u.token, "") {
			seen[row[6]] = true
		}

		require.Len(t, seen, n)
		require.Len(t, e.export(t, u.token, ""), n)
	}

	stop.Store(true)
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Error(err)
	}

	require.Greater(t, edits.Load(), int32(50))
}

// База обрывает соединение, пока файл собирается: человек видит ошибку, а не половину истории.
func TestExportDB_DatabaseFailsMidway(t *testing.T) {
	t.Setenv("TMPDIR", t.TempDir())
	e := newEnv(t)
	u := e.newUser(t, "anya@test.io")
	const n = 300000
	e.fill(t, u, n)
	failed := 0
	for range 5 {
		done := make(chan resp, 1)
		go func() {
			r, _ := e.doRequest("GET", "/transactions/export", u.token, nil, nil)
			done <- r
		}()
		// ClientWrite: база уже отдаёт строки и ждёт, пока приложение их заберёт.
		var r resp
		for finished := false; !finished; {
			select {
			case r = <-done:
				finished = true
			default:
				require.NoError(t, e.db.Exec(`SELECT pg_terminate_backend(pid) FROM pg_stat_activity
					WHERE datname = current_database() AND pid <> pg_backend_pid() AND wait_event = 'ClientWrite'`).Error)
			}
		}

		if r.status == http.StatusOK { // обрыв не успел, тогда файл должен быть целым
			rows, err := parseExport(r)
			require.NoError(t, err)
			require.Len(t, rows, n)
			continue
		}

		failed++
		require.GreaterOrEqual(t, r.status, 500)
		require.NotContains(t, string(r.body), "op 1")
	}

	require.Positive(t, failed, "ни разу не оборвали посередине")
	require.Len(t, e.export(t, u.token, ""), n)
	left, err := os.ReadDir(os.Getenv("TMPDIR"))
	require.NoError(t, err)
	require.Empty(t, left)
}

// 25 телефонов начали скачивать и замерли. Соединений с базой 20, но приложение работает.
func TestExportDB_SlowDownloadsDoNotBlock(t *testing.T) {
	e := newEnv(t)
	u := e.newUser(t, "anya@test.io")
	e.fill(t, u, 150000) // больше, чем помещается в буферы сети
	var wg sync.WaitGroup
	bodies := make([]*http.Response, 25)
	errs := make([]error, 25)
	for i := range bodies {
		wg.Go(func() {
			req, err := http.NewRequest("GET", e.srv.URL+"/transactions/export", nil)
			if err != nil {
				errs[i] = err
				return
			}

			req.Header.Set("Authorization", "Bearer "+u.token)
			bodies[i], errs[i] = http.DefaultTransport.RoundTrip(req) //nolint:bodyclose // закрываем ниже
		})
	}

	wg.Wait()
	require.NoError(t, errors.Join(errs...))
	defer func() {
		for _, r := range bodies {
			_ = r.Body.Close()
		}
	}()

	start := time.Now()
	for range 20 {
		e.requireAlive(t, true, u.token)
	}

	require.Less(t, time.Since(start), 5*time.Second)
}
