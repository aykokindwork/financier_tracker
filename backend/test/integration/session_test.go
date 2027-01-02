//go:build integration

package integration_test

import (
	"encoding/json"
	"net/http"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	authrepository "github.com/aykokindwork/financier_tracker/internal/features/auth/repository"
	"github.com/aykokindwork/financier_tracker/internal/platform/app/apperr"
)

func (e *env) login(email, password string) (token string, status int, err error) {
	r, err := e.doRequest("POST", "/auth/login", "", nil, map[string]any{"email": email, "password": password})
	if err != nil || r.status != http.StatusOK {
		return "", r.status, err
	}

	var body struct {
		AccessToken string `json:"access_token"`
	}
	err = json.Unmarshal(r.body, &body)
	return body.AccessToken, r.status, err
}

func (e *env) mustLogin(t *testing.T, email, password string) string {
	t.Helper()
	token, status, err := e.login(email, password)
	require.NoError(t, err)
	require.Equal(t, http.StatusOK, status)
	return token
}

func (e *env) requireAlive(t *testing.T, alive bool, token string) {
	t.Helper()
	r := e.call(t, "GET", "/accounts", token, nil, nil)
	if alive {
		require.Equal(t, http.StatusOK, r.status)
		return
	}

	e.requireCode(t, r, http.StatusUnauthorized, "unauthorized")
}

func newPassword(current, next string) map[string]any {
	return map[string]any{"current_password": current, "new_password": next}
}

func TestSessionDB_LogoutClosesOnlyOne(t *testing.T) {
	e := newEnv(t)
	laptop, stranger := e.newUser(t, "anya@test.io"), e.newUser(t, "stranger@test.io")
	phone := e.mustLogin(t, "anya@test.io", "password123")

	require.Equal(t, http.StatusNoContent, e.call(t, "POST", "/auth/logout", laptop.token, nil, nil).status)
	e.requireAlive(t, false, laptop.token)
	e.requireAlive(t, true, phone)
	e.requireAlive(t, true, stranger.token)
	e.requireCode(t, e.call(t, "POST", "/auth/logout", laptop.token, nil, nil), 401, "unauthorized")
	e.requireCode(t, e.call(t, "POST", "/auth/logout", "", nil, nil), 401, "unauthorized")
}

func TestSessionDB_ChangePassword(t *testing.T) {
	e := newEnv(t)
	laptop, stranger := e.newUser(t, "anya@test.io"), e.newUser(t, "stranger@test.io")
	phone := e.mustLogin(t, "anya@test.io", "password123")
	change := func(token, current, next string) resp {
		return e.call(t, "POST", "/auth/password", token, nil, newPassword(current, next))
	}

	e.requireCode(t, change(laptop.token, "wrong", "new-password"), 403, "wrong_password")
	e.requireCode(t, change(laptop.token, "password123", "short"), 400, "invalid_request")
	e.requireCode(t, change("", "password123", "new-password"), 401, "unauthorized")
	e.requireAlive(t, true, phone) // неудачные попытки никого не выкинули

	require.Equal(t, http.StatusNoContent, change(laptop.token, "password123", "new-password").status)
	e.requireAlive(t, true, laptop.token)
	e.requireAlive(t, false, phone)
	e.requireAlive(t, true, stranger.token)

	_, status, err := e.login("anya@test.io", "password123")
	require.NoError(t, err)
	require.Equal(t, http.StatusUnauthorized, status)
	e.requireAlive(t, true, e.mustLogin(t, "anya@test.io", "new-password"))
}

func TestSessionDB_LoginRemovesExpired(t *testing.T) {
	e := newEnv(t)
	u := e.newUser(t, "anya@test.io")
	require.NoError(t, e.db.Exec("UPDATE sessions SET expires_at = now() - interval '1 minute'").Error)
	token := e.mustLogin(t, "anya@test.io", "password123")

	e.requireAlive(t, false, u.token)
	e.requireAlive(t, true, token)
	var n int
	require.NoError(t, e.db.Raw("SELECT count(*) FROM sessions").Scan(&n).Error)
	require.Equal(t, 1, n)
}

// Самый опасный момент: пароль уже проверен, а его как раз меняют. Вход должен дождаться смены и получить отказ.
func TestSessionDB_LoginWaitsForChange(t *testing.T) {
	e := newEnv(t)
	e.newUser(t, "anya@test.io")
	repo := authrepository.NewUserRepository(e.db)
	checked, err := repo.GetByEmail(t.Context(), "anya@test.io") // старый хеш, он подошёл
	require.NoError(t, err)

	change := e.db.Begin()
	defer change.Rollback()
	require.NoError(t, change.Exec("UPDATE users SET password_hash = 'new' WHERE id = ?", checked.ID).Error)
	require.NoError(t, change.Exec("DELETE FROM sessions WHERE user_id = ?", checked.ID).Error)

	done := make(chan error, 1)
	go func() {
		_, err := repo.CreateSession(t.Context(), checked, []byte("hash"), time.Now().Add(time.Hour))
		done <- err
	}()
	require.Eventually(t, func() bool {
		var waiting bool
		err := e.db.Raw(`SELECT EXISTS (SELECT 1 FROM pg_stat_activity
			WHERE datname = current_database() AND wait_event_type = 'Lock')`).Scan(&waiting).Error
		return err == nil && waiting
	}, 5*time.Second, 10*time.Millisecond, "вход не ждёт смену пароля")

	require.NoError(t, change.Commit().Error)
	require.ErrorIs(t, <-done, apperr.ErrInvalidCredentials)
	var n int
	require.NoError(t, e.db.Raw("SELECT count(*) FROM sessions").Scan(&n).Error)
	require.Zero(t, n)
}

// Вход по старому паролю в момент его смены: либо отказ, либо сессию закроет смена.
func TestSessionDB_ConcurrentLoginAndChange(t *testing.T) {
	e := newEnv(t)
	u := e.newUser(t, "anya@test.io")
	old := "password123"
	for _, next := range []string{"password-1", "password-2", "password-3"} {
		var mu sync.Mutex
		var tokens []string
		var wg sync.WaitGroup
		for range 4 { // меньше пяти, чтобы не сработал лимит входа
			wg.Go(func() {
				token, _, err := e.login("anya@test.io", old)
				mu.Lock()
				defer mu.Unlock()
				if err != nil {
					t.Error(err)
				}

				if token != "" {
					tokens = append(tokens, token)
				}
			})
		}

		r := e.call(t, "POST", "/auth/password", u.token, nil, newPassword(old, next))
		wg.Wait()
		require.Equal(t, http.StatusNoContent, r.status, string(r.body))
		for _, token := range tokens {
			e.requireAlive(t, false, token)
		}

		e.requireAlive(t, true, u.token)
		e.mustLogin(t, "anya@test.io", next) // обнуляет счётчик неудач
		old = next
	}
}

// Две смены сразу с одним старым паролем: проходит одна, вторая видит, что пароль уже другой.
func TestSessionDB_ConcurrentChanges(t *testing.T) {
	e := newEnv(t)
	first := e.newUser(t, "anya@test.io").token
	second := e.mustLogin(t, "anya@test.io", "password123")

	status := make([]int, 2)
	var wg sync.WaitGroup
	for i, token := range []string{first, second} {
		wg.Go(func() {
			r, err := e.doRequest("POST", "/auth/password", token, nil, newPassword("password123", "password-new"+token[len(token)-1:]))
			if err != nil {
				t.Error(err)
			}

			status[i] = r.status
		})
	}

	wg.Wait()
	winner, loser := first, second
	if status[1] == http.StatusNoContent {
		winner, loser = second, first
	}

	require.ElementsMatch(t, []int{http.StatusNoContent, status[0] + status[1] - http.StatusNoContent}, status)
	require.Contains(t, []int{http.StatusForbidden, http.StatusUnauthorized}, status[0]+status[1]-http.StatusNoContent)
	e.requireAlive(t, true, winner)
	e.requireAlive(t, false, loser)
}
