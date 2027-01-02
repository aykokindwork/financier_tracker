//go:build integration

package integration_test

import (
	"context"
	"fmt"
	"maps"
	"net/http"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	authrepository "github.com/aykokindwork/financier_tracker/internal/features/auth/repository"
	budgetrepository "github.com/aykokindwork/financier_tracker/internal/features/budget/repository"
	budgetservice "github.com/aykokindwork/financier_tracker/internal/features/budget/service"
	outboxmodel "github.com/aykokindwork/financier_tracker/internal/features/outbox/model"
	reportrepository "github.com/aykokindwork/financier_tracker/internal/features/report/repository"
	reportservice "github.com/aykokindwork/financier_tracker/internal/features/report/service"
	"github.com/aykokindwork/financier_tracker/internal/platform/brokers/kafkax"
)

func (e *env) deleteAccount(t *testing.T, token, password string) resp {
	t.Helper()
	return e.call(t, "POST", "/auth/delete-account", token, nil, map[string]any{"password": password})
}

// dump это содержимое всех таблиц, кроме служебных. Новая таблица попадёт сюда сама.
func (e *env) dump(t *testing.T) map[string]string {
	t.Helper()
	var tables []string
	require.NoError(t, e.db.Raw(`SELECT table_name FROM information_schema.tables
		WHERE table_schema = 'public' AND table_type = 'BASE TABLE'
		AND table_name NOT IN ('goose_db_version', 'processed_events')`).Scan(&tables).Error)
	out := map[string]string{}
	for _, table := range tables {
		var rows string
		require.NoError(t, e.db.Raw("SELECT COALESCE(string_agg(r::text, E'\n' ORDER BY r::text), '') FROM "+table+" r").Scan(&rows).Error)
		out[table] = rows
	}

	return out
}

func (e *env) events(t *testing.T) []kafkax.Message {
	t.Helper()
	var events []outboxmodel.OutboxEvent
	require.NoError(t, e.db.Raw("SELECT id, event_type, payload FROM outbox_events ORDER BY id").Scan(&events).Error)
	out := make([]kafkax.Message, 0, len(events))
	for _, ev := range events {
		out = append(out, kafkax.Message{
			Value:   ev.Payload,
			Headers: map[string]string{"event_id": fmt.Sprint(ev.ID), "event_type": ev.EventType},
		})
	}

	return out
}

// handle отдаёт события обоим обработчикам, как это делает Kafka.
func (e *env) handle(t *testing.T, events []kafkax.Message) {
	t.Helper()
	totals := reportservice.NewAggregator(reportrepository.NewAggregateRepository(e.db))
	alerts := budgetservice.NewAlertService(budgetrepository.NewAlertRepository(e.db))
	for _, m := range events {
		require.NoError(t, totals.Handle(context.Background(), m))
		require.NoError(t, alerts.Handle(context.Background(), m))
	}
}

// useEverything создаёт данные во всех таблицах.
func (e *env) useEverything(t *testing.T, u user) {
	t.Helper()
	ok := func(r resp) int64 {
		require.Less(t, r.status, 300, string(r.body))
		if len(r.body) == 0 {
			return 0
		}

		return decode[txResp](t, r.body).ID
	}
	second := ok(e.call(t, "POST", "/accounts", u.token, nil, map[string]any{"name": "Savings", "currency": "USD"}))
	empty := ok(e.call(t, "POST", "/accounts", u.token, nil, map[string]any{"name": "Empty", "currency": "USD"}))
	ok(e.call(t, "DELETE", fmt.Sprintf("/accounts/%d", empty), u.token, nil, nil))
	cafe := e.newCategory(t, u.token, "Cafe", "expense")
	ok(e.setBudget(t, u.token, u.categoryID, 100, "USD"))

	e.forgot(t, u.email)
	e.spendNow(t, u, u.categoryID, 500)
	id := ok(e.call(t, "POST", "/transactions", u.token, idem("all-1"), txBody(u, 300)))
	ok(e.call(t, "PATCH", fmt.Sprintf("/transactions/%d", id), u.token, nil, map[string]any{"category_id": cafe, "remember": true}))
	e.removeOK(t, u.token, ok(e.call(t, "POST", "/transactions", u.token, idem("all-2"), txBody(u, 200))))
	e.importOK(t, u.token, "all-csv", csvHeader+"2026-12-20,Card,Food,3,milk\n")
	pairs := e.duplicates(t, u.token, "").Pairs
	require.Len(t, pairs, 1)
	ok(e.ignore(t, u.token, pairs[0].First.ID, pairs[0].Second.ID))
	ok(e.call(t, "POST", "/transfers", u.token, idem("all-3"),
		map[string]any{"from_account_id": u.accountID, "to_account_id": second, "amount": 50}))
}

func TestDeleteAccountDB_NothingLeft(t *testing.T) {
	e := newEnv(t)
	stranger := e.newUser(t, "stranger@test.io")
	e.useEverything(t, stranger)
	e.handle(t, e.events(t))
	before := e.dump(t)
	for table, rows := range before {
		require.NotEmpty(t, rows, "таблица %s пустая: добавь её в useEverything", table)
	}

	anya := e.newUser(t, "anya@test.io")
	phone := e.mustLogin(t, "anya@test.io", "password123")
	e.useEverything(t, anya)
	events := e.events(t)
	e.handle(t, events)

	e.requireCode(t, e.deleteAccount(t, anya.token, "wrong"), 403, "wrong_password")
	e.requireCode(t, e.deleteAccount(t, "", "password123"), 401, "unauthorized")
	e.requireAlive(t, true, phone)

	require.Equal(t, http.StatusNoContent, e.deleteAccount(t, anya.token, "password123").status)
	require.Equal(t, before, e.dump(t)) // данные Ани исчезли, чужие не тронуты
	e.requireAlive(t, false, anya.token)
	e.requireAlive(t, false, phone)
	e.requireAlive(t, true, stranger.token)
	_, status, err := e.login("anya@test.io", "password123")
	require.NoError(t, err)
	require.Equal(t, http.StatusUnauthorized, status)

	// Kafka отдаёт события ещё раз, и те, что не успели прийти до удаления: ничего не появляется и не падает.
	require.NoError(t, e.db.Exec("DELETE FROM processed_events").Error)
	e.handle(t, events[len(e.events(t)):])
	require.Equal(t, before, e.dump(t))

	again := e.newUser(t, "anya@test.io") // почта свободна, история пустая
	require.JSONEq(t, `[]`, string(e.call(t, "GET", "/transactions", again.token, nil, nil).body))
}

// Обработчик уже считает событие, а аккаунт в этот момент удаляют: сумма не должна остаться без хозяина.
func TestDeleteAccountDB_AggregatorWaits(t *testing.T) {
	e := newEnv(t)
	u := e.newUser(t, "anya@test.io")
	require.Equal(t, http.StatusCreated, e.call(t, "POST", "/transactions", u.token, idem("w"), txBody(u, 100)).status)
	events := e.events(t)

	deletion := e.db.Begin() // удаление остановилось на полпути: пользователь занят, счета ещё видны
	defer deletion.Rollback()
	require.NoError(t, deletion.Exec("SELECT 1 FROM users FOR UPDATE").Error)

	done := make(chan error, 1)
	agg := reportservice.NewAggregator(reportrepository.NewAggregateRepository(e.db))
	go func() { done <- agg.Handle(context.Background(), events[0]) }()
	require.Eventually(t, func() bool {
		var waiting bool
		err := e.db.Raw(`SELECT EXISTS (SELECT 1 FROM pg_stat_activity
			WHERE datname = current_database() AND wait_event_type = 'Lock')`).Scan(&waiting).Error
		return err == nil && waiting
	}, 4*time.Second, 10*time.Millisecond, "обработчик не ждёт удаление")

	for _, q := range []string{
		"DELETE FROM transactions", "DELETE FROM accounts", "DELETE FROM categories", "DELETE FROM outbox_events", "DELETE FROM users",
	} {
		require.NoError(t, deletion.Exec(q).Error)
	}

	require.NoError(t, deletion.Commit().Error)
	require.NoError(t, <-done)
	require.Empty(t, e.dump(t)["monthly_totals"])
}

// Пароль сменили, пока его проверяли: удалять по старому нельзя.
func TestDeleteAccountDB_PasswordAlreadyChanged(t *testing.T) {
	e := newEnv(t)
	e.newUser(t, "anya@test.io")
	repo := authrepository.NewUserRepository(e.db)
	checked, err := repo.GetByEmail(t.Context(), "anya@test.io")
	require.NoError(t, err)
	require.NoError(t, e.db.Exec("UPDATE users SET password_hash = 'new'").Error)

	require.Error(t, repo.DeleteUser(t.Context(), checked))
	require.NotEmpty(t, e.dump(t)["users"])
}

// Удаление посреди потока запросов: оно проходит, и после всех запросов не остаётся ни строки.
func TestDeleteAccountDB_Concurrent(t *testing.T) {
	e := newEnv(t)
	empty := maps.Clone(e.dump(t))
	for round := range 2 {
		u := e.newUser(t, "anya@test.io")
		second := decode[txResp](t, e.call(t, "POST", "/accounts", u.token, nil, map[string]any{"name": "B", "currency": "USD"}).body).ID
		id := decode[txResp](t, e.call(t, "POST", "/transactions", u.token, idem("c"), txBody(u, 100)).body).ID
		agg := reportservice.NewAggregator(reportrepository.NewAggregateRepository(e.db))
		events := e.events(t)

		var wg sync.WaitGroup
		var stop atomic.Bool
		// Каждый поток шлёт запросы без остановки, пока аккаунт не исчезнет: так удаление точно застанет их на полпути.
		stream := func(fn func(i int) (resp, error)) {
			wg.Go(func() {
				for i := 0; !stop.Load(); i++ {
					r, err := fn(i)
					if err != nil || r.status >= 500 {
						t.Errorf("round %d: %d %s %v", round, r.status, r.body, err)
						return
					}

					if r.status == http.StatusUnauthorized {
						return
					}
				}
			})
		}
		for w := range 3 {
			stream(func(i int) (resp, error) {
				return e.doRequest("POST", "/transactions", u.token, idem(fmt.Sprint("c", w, "-", i)), txBody(u, 100))
			})
			stream(func(i int) (resp, error) {
				return e.doRequest("PATCH", fmt.Sprintf("/transactions/%d", id), u.token, nil, map[string]any{"amount": 200 + 10*i + w})
			})
		}
		stream(func(i int) (resp, error) {
			return e.doRequest("POST", "/transfers", u.token, idem(fmt.Sprint("t", i)),
				map[string]any{"from_account_id": second, "to_account_id": u.accountID, "amount": 5})
		})
		stream(func(i int) (resp, error) {
			return e.doRequest("POST", "/accounts", u.token, nil, map[string]any{"name": fmt.Sprint("C", i), "currency": "USD"})
		})
		stream(func(i int) (resp, error) {
			return e.doRequest("PUT", categoryPath(u.categoryID)+"/budget", u.token, nil, map[string]any{"amount": 100 + i, "currency": "USD"})
		})
		stream(func(i int) (resp, error) {
			if err := agg.Handle(context.Background(), events[0]); err != nil {
				return resp{}, err
			}

			return e.doRequest("GET", "/accounts", u.token, nil, nil)
		})

		r := e.deleteAccount(t, u.token, "password123")
		stop.Store(r.status != http.StatusNoContent) // не удалилось: потоки сами не остановятся
		wg.Wait()
		require.Equal(t, http.StatusNoContent, r.status, string(r.body))
		require.Equal(t, empty, e.dump(t))
	}
}

// Удаление ждёт долгий запрос, а новые уже не пускает: иначе их поток не дал бы удалить аккаунт никогда.
func TestDeleteAccountDB_ClosesSessionsFirst(t *testing.T) {
	e := newEnv(t)
	u := e.newUser(t, "anya@test.io")

	slow := e.db.Begin() // запрос, который ещё пишет данные
	defer slow.Rollback()
	require.NoError(t, slow.Exec("SELECT 1 FROM users FOR KEY SHARE").Error)

	done := make(chan resp, 1)
	go func() {
		r, _ := e.doRequest("POST", "/auth/delete-account", u.token, nil, map[string]any{"password": "password123"})
		done <- r
	}()
	require.Eventually(t, func() bool {
		r, err := e.doRequest("GET", "/accounts", u.token, nil, nil)
		return err == nil && r.status == http.StatusUnauthorized
	}, 10*time.Second, 20*time.Millisecond)
	require.Empty(t, done) // само удаление ещё ждёт

	require.NoError(t, slow.Commit().Error)
	require.Equal(t, http.StatusNoContent, (<-done).status)
}
