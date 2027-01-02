//go:build integration

package integration_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"math/rand/v2"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

type tokens struct{ Access, Refresh string }

const refreshCookie = "__Host-refresh_token"

// readTokens берёт access из тела, а refresh из cookie, как браузер.
func readTokens(r resp) (tokens, error) {
	var body struct {
		Access string `json:"access_token"`
	}
	if err := json.Unmarshal(r.body, &body); err != nil {
		return tokens{}, err
	}

	c, err := refreshCookieOf(r)
	if err != nil {
		return tokens{}, err
	}

	return tokens{Access: body.Access, Refresh: c.Value}, nil
}

func refreshCookieOf(r resp) (*http.Cookie, error) {
	for _, c := range (&http.Response{Header: r.header}).Cookies() {
		if c.Name == refreshCookie {
			return c, nil
		}
	}

	return nil, errors.New("в ответе нет cookie с refresh-токеном")
}

func mustTokens(t *testing.T, r resp) tokens {
	t.Helper()
	got, err := readTokens(r)
	require.NoError(t, err)
	return got
}

func (e *env) enter(t *testing.T, email, password string) tokens {
	t.Helper()
	r := e.call(t, "POST", "/auth/login", "", nil, map[string]any{"email": email, "password": password})
	require.Equal(t, http.StatusOK, r.status, string(r.body))
	return mustTokens(t, r)
}

func (e *env) tryRefresh(token string) (resp, error) {
	return e.doRequest("POST", "/auth/refresh", "", map[string]string{"Cookie": refreshCookie + "=" + token}, nil)
}

func (e *env) refresh(t *testing.T, token string) tokens {
	t.Helper()
	r, err := e.tryRefresh(token)
	require.NoError(t, err)
	require.Equal(t, http.StatusOK, r.status, string(r.body))
	return mustTokens(t, r)
}

func (e *env) refreshFails(t *testing.T, token, code string) {
	t.Helper()
	r, err := e.tryRefresh(token)
	require.NoError(t, err)
	e.requireCode(t, r, http.StatusUnauthorized, code)
}

// skip сдвигает время последнего обновления и срок сессий в прошлое, как будто прошло d.
func (e *env) skip(t *testing.T, d time.Duration) {
	t.Helper()
	require.NoError(t, e.db.Exec(`UPDATE sessions SET refreshed_at = refreshed_at - make_interval(secs => ?),
		expires_at = expires_at - make_interval(secs => ?)`, d.Seconds(), d.Seconds()).Error)
}

// Access истекает по-настоящему, а человек продолжает работать без пароля.
func TestRefreshDB_AccessExpires(t *testing.T) {
	e := newEnvTTL(t, 2*time.Second, time.Hour)
	e.newUser(t, "anya@test.io")
	first := e.enter(t, "anya@test.io", "password123")
	for table, rows := range e.dump(t) {
		_, secret, _ := strings.Cut(first.Refresh, ".")
		require.NotContains(t, rows, secret, table) // в базе только хеш
	}

	e.requireAlive(t, true, first.Access)
	time.Sleep(2100 * time.Millisecond)
	e.requireAlive(t, false, first.Access)

	second := e.refresh(t, first.Refresh)
	require.NotEqual(t, first.Refresh, second.Refresh)
	e.requireAlive(t, true, second.Access)
}

// Раз в 29 дней человек заходит целый год, и пароль не спрашивают. Пропал на 30 дней: вход заново.
func TestRefreshDB_SessionLifetime(t *testing.T) {
	e := newEnv(t)
	e.newUser(t, "anya@test.io")
	token := e.enter(t, "anya@test.io", "password123").Refresh
	for range 13 {
		e.skip(t, 29*24*time.Hour)
		token = e.refresh(t, token).Refresh
	}

	e.skip(t, 30*24*time.Hour+time.Second)
	e.refreshFails(t, token, "unauthorized")
}

// Срок refresh берётся из настроек, и каждое обновление отсчитывает его заново. Время настоящее.
func TestRefreshDB_ConfiguredLifetime(t *testing.T) {
	e := newEnvTTL(t, time.Second, 3*time.Second)
	e.newUser(t, "anya@test.io")
	token := e.enter(t, "anya@test.io", "password123").Refresh
	for range 3 { // вместе 6 секунд, вдвое больше срока
		time.Sleep(2 * time.Second)
		token = e.refresh(t, token).Refresh
	}

	time.Sleep(3100 * time.Millisecond)
	e.refreshFails(t, token, "unauthorized")
}

// Вор и хозяин с одним токеном: кто бы ни пришёл вторым, сессия закрывается для обоих.
func TestRefreshDB_StolenToken(t *testing.T) {
	for name, generations := range map[string]int{"right after": 1, "much later": 5} {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t)
			e.newUser(t, "anya@test.io")
			laptop, phone := e.enter(t, "anya@test.io", "password123"), e.enter(t, "anya@test.io", "password123")

			thief := tokens{Refresh: phone.Refresh}
			for range generations {
				thief = e.refresh(t, thief.Refresh)
				e.skip(t, time.Minute)
			}

			e.requireAlive(t, true, thief.Access)
			e.refreshFails(t, phone.Refresh, "refresh_token_reused")
			e.requireAlive(t, false, thief.Access) // сразу, не дожидаясь 15 минут
			e.refreshFails(t, thief.Refresh, "unauthorized")
			e.requireAlive(t, true, laptop.Access) // другое устройство не задело
			e.refresh(t, laptop.Refresh)
			e.enter(t, "anya@test.io", "password123") // хозяйка знает пароль, вор нет
		})
	}
}

// Ответ не дошёл: повтор в течение 30 секунд получает тот же токен, позже уже нет.
func TestRefreshDB_LostAnswer(t *testing.T) {
	e := newEnv(t)
	e.newUser(t, "anya@test.io")
	old := e.enter(t, "anya@test.io", "password123").Refresh
	lost := e.refresh(t, old)
	e.skip(t, 25*time.Second)
	again := e.refresh(t, old)
	require.Equal(t, lost.Refresh, again.Refresh)
	e.requireAlive(t, true, again.Access)

	e.skip(t, 6*time.Second) // повтор не продлевает окно
	e.refreshFails(t, old, "refresh_token_reused")
}

func TestRefreshDB_ClosedSessions(t *testing.T) {
	for name, closeIt := range map[string]func(*testing.T, *env, tokens) resp{
		"logout": func(t *testing.T, e *env, phone tokens) resp {
			return e.call(t, "POST", "/auth/logout", phone.Access, nil, nil)
		},
		"password changed on laptop": func(t *testing.T, e *env, _ tokens) resp {
			laptop := e.enter(t, "anya@test.io", "password123")
			r := e.call(t, "POST", "/auth/password", laptop.Access, nil, newPassword("password123", "new-password"))
			e.refresh(t, laptop.Refresh) // там, где сменили пароль, вход остаётся
			return r
		},
		"password reset": func(t *testing.T, e *env, _ tokens) resp {
			return e.reset(t, e.link(t, "anya@test.io"), "new-password")
		},
		"account deleted": func(t *testing.T, e *env, phone tokens) resp {
			return e.deleteAccount(t, phone.Access, "password123")
		},
	} {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t)
			e.newUser(t, "anya@test.io")
			phone := e.enter(t, "anya@test.io", "password123")
			require.Equal(t, http.StatusNoContent, closeIt(t, e, phone).status)
			e.refreshFails(t, phone.Refresh, "unauthorized")
		})
	}
}

func TestRefreshDB_BadTokens(t *testing.T) {
	e := newEnv(t)
	anya := e.newUser(t, "anya@test.io")
	good := e.enter(t, "anya@test.io", "password123")
	_, secret, _ := strings.Cut(good.Refresh, ".")
	for _, token := range []string{
		"garbage", ".", "." + secret, secret, good.Access, "' OR 1=1 --",
		"00000000-0000-0000-0000-000000000000." + secret,
	} {
		e.refreshFails(t, token, "unauthorized")
	}

	e.refreshFails(t, "", "unauthorized")
	e.requireCode(t, e.call(t, "POST", "/auth/refresh", "", nil, nil), 401, "unauthorized") // cookie нет совсем
	inBody := map[string]any{"refresh_token": good.Refresh}
	e.requireCode(t, e.call(t, "POST", "/auth/refresh", "", nil, inBody), 401, "unauthorized")   // в теле не принимаем
	e.requireCode(t, e.call(t, "GET", "/accounts", good.Refresh, nil, nil), 401, "unauthorized") // refresh не заменяет access
	e.requireAlive(t, true, good.Access)
	e.requireAlive(t, true, anya.token)
	e.refresh(t, good.Refresh)
}

// Запрос со старым токеном застрял, а сессия ушла на два обновления вперёд. Он не должен вернуть её назад.
func TestRefreshDB_WaitsForAnother(t *testing.T) {
	e := newEnv(t)
	e.newUser(t, "anya@test.io")
	old := e.enter(t, "anya@test.io", "password123").Refresh
	id, _, _ := strings.Cut(old, ".")

	tx := e.db.Begin()
	defer tx.Rollback()
	require.NoError(t, tx.Exec(`UPDATE sessions SET refresh_hash = 'third', prev_refresh_hash = 'second', refreshed_at = now()
		WHERE id = ?`, id).Error)
	done := make(chan resp, 1)
	go func() {
		r, _ := e.tryRefresh(old)
		done <- r
	}()
	require.Eventually(t, func() bool {
		var waiting bool
		err := e.db.Raw(`SELECT EXISTS (SELECT 1 FROM pg_stat_activity
			WHERE datname = current_database() AND wait_event_type = 'Lock')`).Scan(&waiting).Error
		return err == nil && waiting
	}, 5*time.Second, 10*time.Millisecond)
	require.NoError(t, tx.Commit().Error)
	e.requireCode(t, <-done, 401, "refresh_token_reused")
}

// Обновление и закрытие сессии одновременно: после выхода не остаётся ни одного живого токена.
func TestRefreshDB_ConcurrentWithClose(t *testing.T) {
	e := newEnv(t)
	u := e.newUser(t, "anya@test.io")
	password := "password123"
	for round := range 6 {
		phone := e.enter(t, "anya@test.io", password)
		next := fmt.Sprintf("password-%d", round)
		got := make([]resp, 5)
		errs := make([]error, 6)
		var closed resp
		var wg sync.WaitGroup
		for i := range got {
			wg.Go(func() { got[i], errs[i] = e.tryRefresh(phone.Refresh) })
		}

		wg.Go(func() {
			if round%2 == 0 {
				closed, errs[5] = e.doRequest("POST", "/auth/logout", phone.Access, nil, nil)
				return
			}

			closed, errs[5] = e.doRequest("POST", "/auth/password", u.token, nil, newPassword(password, next))
		})
		wg.Wait()
		require.NoError(t, errors.Join(errs...))
		require.Equal(t, http.StatusNoContent, closed.status, string(closed.body))
		if round%2 == 1 {
			password = next
		}

		for _, r := range got {
			require.Contains(t, []int{http.StatusOK, http.StatusUnauthorized}, r.status, string(r.body))
			if r.status == http.StatusOK {
				fresh := mustTokens(t, r)
				e.requireAlive(t, false, fresh.Access)
				e.refreshFails(t, fresh.Refresh, "unauthorized")
			}
		}
	}
}

// device ведёт себя как настоящее приложение: общее хранилище токенов на все вкладки,
// получил 401, обновил токен, повторил запрос. Часть ответов на обновление теряется.
type device struct {
	e         *env
	mu        sync.Mutex
	saved     tokens
	refreshes atomic.Int32
	lost      atomic.Int32
}

func (d *device) load() tokens {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.saved
}

func (d *device) get(path string) error {
	for range 20 {
		now := d.load()
		r, err := d.e.doRequest("GET", path, now.Access, nil, nil)
		if err != nil {
			return err
		}

		if r.status == http.StatusOK {
			return nil
		}

		if r.status != http.StatusUnauthorized {
			return fmt.Errorf("%s: %d %s", path, r.status, r.body)
		}

		r, err = d.e.tryRefresh(now.Refresh)
		if err != nil {
			return err
		}

		if r.status != http.StatusOK {
			return fmt.Errorf("выкинуло из аккаунта: %d %s", r.status, r.body)
		}

		if d.refreshes.Add(1)%3 == 0 { // сервер ответил, но связь оборвалась. По счёту, а не случайно: иначе может не выпасть ни разу
			d.lost.Add(1)
			continue
		}

		fresh, err := readTokens(r)
		if err != nil {
			return err
		}

		d.mu.Lock()
		d.saved = fresh
		d.mu.Unlock()
	}

	return errors.New("не получилось за 20 попыток")
}

// Два устройства по четыре вкладки работают 12 секунд, access живёт 2. Никого не должно выкинуть.
func TestRefreshDB_ConcurrentRealClients(t *testing.T) {
	e := newEnvTTL(t, 2*time.Second, time.Hour)
	e.newUser(t, "anya@test.io")
	devices := []*device{{e: e}, {e: e}}
	for _, d := range devices {
		d.saved = e.enter(t, "anya@test.io", "password123")
	}

	until := time.Now().Add(12 * time.Second)
	var wg sync.WaitGroup
	errs := make(chan error, 8)
	for _, d := range devices {
		for range 4 {
			wg.Go(func() {
				for time.Now().Before(until) {
					if err := d.get("/accounts"); err != nil {
						errs <- err
						return
					}

					time.Sleep(time.Duration(rand.IntN(40)) * time.Millisecond)
				}
			})
		}
	}

	wg.Wait()
	close(errs)
	for err := range errs {
		t.Error(err)
	}

	for i, d := range devices {
		t.Logf("устройство %d: обновлений %d, ответов потеряно %d", i+1, d.refreshes.Load(), d.lost.Load())
		require.Greater(t, d.refreshes.Load(), int32(5))
		require.Positive(t, d.lost.Load())
	}
}
