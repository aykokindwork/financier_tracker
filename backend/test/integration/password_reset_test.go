//go:build integration

package integration_test

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	authrepository "github.com/aykokindwork/financier_tracker/internal/features/auth/repository"
	authservice "github.com/aykokindwork/financier_tracker/internal/features/auth/service"
	"github.com/aykokindwork/financier_tracker/internal/platform/app/apperr"
)

const resetPage = "https://example.com/reset-password"

type letter struct{ to, token string }

// mailbox вместо почтового сервера: запоминает письма или отвечает ошибкой.
type mailbox struct {
	mu      sync.Mutex
	letters []letter
	err     error
}

var tokenInLink = regexp.MustCompile(regexp.QuoteMeta(resetPage) + `#token=([\w-]{43})\n`)

func (m *mailbox) Send(_ context.Context, to, _, text string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	found := tokenInLink.FindStringSubmatch(text)
	if found == nil {
		return errors.New("no link in the letter")
	}

	m.letters = append(m.letters, letter{to, found[1]})
	return m.err
}

func (m *mailbox) last(t *testing.T) letter {
	t.Helper()
	require.NotEmpty(t, m.letters)
	return m.letters[len(m.letters)-1]
}

func (e *env) mailer(m *mailbox) *authservice.ResetMailer {
	return authservice.NewResetMailer(authrepository.NewUserRepository(e.db), m, resetPage)
}

func (e *env) forgot(t *testing.T, email string) {
	t.Helper()
	r := e.call(t, "POST", "/auth/forgot-password", "", nil, map[string]any{"email": email})
	require.Equal(t, http.StatusNoContent, r.status, string(r.body))
	require.Empty(t, r.body)
}

// link запрашивает письмо и возвращает код из него.
func (e *env) link(t *testing.T, email string) string {
	t.Helper()
	var box mailbox
	e.forgot(t, email)
	require.NoError(t, e.mailer(&box).SendPending(context.Background()))
	require.Len(t, box.letters, 1)
	require.Equal(t, email, box.letters[0].to)
	return box.letters[0].token
}

func resetBody(token, password string) map[string]any {
	return map[string]any{"token": token, "new_password": password}
}

func (e *env) reset(t *testing.T, token, password string) resp {
	t.Helper()
	return e.call(t, "POST", "/auth/reset-password", "", nil, resetBody(token, password))
}

func (e *env) resets(t *testing.T) (n int) {
	t.Helper()
	require.NoError(t, e.db.Raw("SELECT count(*) FROM password_resets").Scan(&n).Error)
	return n
}

func TestResetDB_NewPassword(t *testing.T) {
	e := newEnv(t)
	anya, stranger := e.newUser(t, "anya@test.io"), e.newUser(t, "stranger@test.io")
	phone := e.mustLogin(t, anya.email, "password123")
	for range 5 { // вспоминала пароль, пока не кончились попытки
		_, status, err := e.login(anya.email, "wrong")
		require.NoError(t, err)
		require.Equal(t, http.StatusUnauthorized, status)
	}

	token := e.link(t, anya.email)
	for table, rows := range e.dump(t) {
		require.NotContains(t, rows, token, table) // в базе только хеш
	}

	e.requireCode(t, e.reset(t, token, "short"), 400, "invalid_request")
	e.requireCode(t, e.reset(t, token, strings.Repeat("я", 40)), 400, "password_too_long")
	e.requireCode(t, e.reset(t, "made-up", "new-password"), 400, "reset_link_invalid")
	e.requireAlive(t, true, phone) // код ещё не потрачен, входы на месте

	require.Equal(t, http.StatusNoContent, e.reset(t, token, "new-password").status)
	e.requireAlive(t, false, anya.token)
	e.requireAlive(t, false, phone)
	e.requireAlive(t, true, stranger.token)
	e.requireAlive(t, true, e.mustLogin(t, anya.email, "new-password")) // сразу, без ожидания
	_, status, err := e.login(anya.email, "password123")
	require.NoError(t, err)
	require.Equal(t, http.StatusUnauthorized, status)
	e.mustLogin(t, stranger.email, "password123")

	e.requireCode(t, e.reset(t, token, "third-password"), 400, "reset_link_invalid")
	require.Zero(t, e.resets(t))
}

func TestResetDB_UnknownEmail(t *testing.T) {
	e := newEnv(t)
	e.forgot(t, "nobody@test.io")
	var box mailbox
	require.NoError(t, e.mailer(&box).SendPending(context.Background()))
	require.Empty(t, box.letters)
	require.Zero(t, e.resets(t)) // чужие почты не храним
}

func TestResetDB_DeadLinks(t *testing.T) {
	for name, kill := range map[string]func(*env, user){
		"new request": func(e *env, u user) { e.link(t, u.email) },
		"expired": func(e *env, _ user) {
			require.NoError(t, e.db.Exec("UPDATE password_resets SET expires_at = now() - interval '1 second'").Error)
		},
		"password changed": func(e *env, u user) {
			r := e.call(t, "POST", "/auth/password", u.token, nil, newPassword("password123", "changed-password"))
			require.Equal(t, http.StatusNoContent, r.status)
		},
		"account deleted": func(e *env, u user) {
			require.Equal(t, http.StatusNoContent, e.deleteAccount(t, u.token, "password123").status)
			e.newUser(t, u.email) // новый аккаунт с той же почтой старая ссылка не откроет
		},
	} {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t)
			u := e.newUser(t, "anya@test.io")
			token := e.link(t, u.email)
			kill(e, u)
			e.requireCode(t, e.reset(t, token, "new-password"), 400, "reset_link_invalid")
		})
	}
}

func TestResetDB_ExpiredIsCleaned(t *testing.T) {
	e := newEnv(t)
	e.link(t, e.newUser(t, "anya@test.io").email)
	mailer := e.mailer(&mailbox{})
	require.NoError(t, mailer.SendPending(context.Background()))
	require.Equal(t, 1, e.resets(t)) // действующий код не трогаем
	require.NoError(t, e.db.Exec("UPDATE password_resets SET expires_at = now() - interval '1 second'").Error)
	require.NoError(t, mailer.SendPending(context.Background()))
	require.Zero(t, e.resets(t))
}

func TestResetDB_MailServerDown(t *testing.T) {
	e := newEnv(t)
	u := e.newUser(t, "anya@test.io")
	box := &mailbox{err: apperr.ErrMailUnavailable}
	mailer := e.mailer(box)
	minuteLater := func() {
		require.NoError(t, e.db.Exec("UPDATE password_resets SET send_after = send_after - interval '1 minute'").Error)
	}

	e.forgot(t, u.email)
	require.ErrorIs(t, mailer.SendPending(context.Background()), apperr.ErrMailUnavailable)
	require.NoError(t, mailer.SendPending(context.Background()))
	require.Len(t, box.letters, 1) // повтор не сразу
	lost := box.last(t).token

	box.err = nil
	minuteLater()
	require.NoError(t, mailer.SendPending(context.Background()))
	require.Len(t, box.letters, 2)
	e.requireCode(t, e.reset(t, lost, "new-password"), 400, "reset_link_invalid")
	require.Equal(t, http.StatusNoContent, e.reset(t, box.last(t).token, "new-password").status)

	e.forgot(t, u.email) // почта лежала больше часа
	require.NoError(t, e.db.Exec("UPDATE password_resets SET requested_at = now() - interval '61 minutes'").Error)
	require.NoError(t, mailer.SendPending(context.Background()))
	require.Len(t, box.letters, 2)
	require.Zero(t, e.resets(t))
}

// Один несуществующий ящик не задерживает остальных.
func TestResetDB_RejectedMailbox(t *testing.T) {
	e := newEnv(t)
	for _, email := range []string{"a@test.io", "b@test.io"} {
		e.forgot(t, e.newUser(t, email).email)
	}

	box := &mailbox{err: apperr.ErrMailRejected}
	require.NoError(t, e.mailer(box).SendPending(context.Background()))
	require.Len(t, box.letters, 2)
	require.Zero(t, e.resets(t))
}

func TestResetDB_ConcurrentSameLink(t *testing.T) {
	e := newEnv(t)
	u := e.newUser(t, "anya@test.io")
	for range 3 {
		token := e.link(t, u.email)
		codes := make([]int, 10)
		var wg sync.WaitGroup
		for i := range codes {
			wg.Go(func() {
				r, err := e.doRequest("POST", "/auth/reset-password", "", nil, resetBody(token, fmt.Sprintf("new-password-%d", i)))
				if err == nil {
					codes[i] = r.status
				}
			})
		}

		wg.Wait()
		winner := slices.Index(codes, http.StatusNoContent)
		require.GreaterOrEqual(t, winner, 0, codes)
		for i, code := range codes {
			if i != winner {
				require.Equal(t, http.StatusBadRequest, code, codes)
			}
		}

		e.mustLogin(t, u.email, fmt.Sprintf("new-password-%d", winner)) // остался пароль победителя
	}
}

// Ждём именно погашение кода: второй запрос видел код живым, пока первый не закончил.
func TestResetDB_SecondWaitsForFirst(t *testing.T) {
	e := newEnv(t)
	u := e.newUser(t, "anya@test.io")
	token := e.link(t, u.email)
	tx := e.db.Begin()
	defer tx.Rollback()
	require.NoError(t, tx.Exec("UPDATE users SET password_hash = 'first' WHERE email = ?", u.email).Error)
	require.NoError(t, tx.Exec("DELETE FROM password_resets").Error)

	done := make(chan resp, 1)
	go func() {
		r, _ := e.doRequest("POST", "/auth/reset-password", "", nil, resetBody(token, "second-password"))
		done <- r
	}()
	require.Eventually(t, func() bool {
		var waiting bool
		err := e.db.Raw(`SELECT EXISTS (SELECT 1 FROM pg_stat_activity WHERE datname = current_database()
			AND wait_event_type = 'Lock')`).Scan(&waiting).Error
		return err == nil && waiting
	}, 5*time.Second, 20*time.Millisecond)
	require.NoError(t, tx.Commit().Error)
	e.requireCode(t, <-done, 400, "reset_link_invalid")
	var hash string
	require.NoError(t, e.db.Raw("SELECT password_hash FROM users WHERE email = ?", u.email).Scan(&hash).Error)
	require.Equal(t, "first", hash)
}

// Два экземпляра приложения не отправят одно письмо дважды.
func TestResetDB_ConcurrentMailers(t *testing.T) {
	e := newEnv(t)
	require.NoError(t, e.db.Exec(`INSERT INTO users (email, password_hash)
		SELECT 'u' || n || '@test.io', 'x' FROM generate_series(1, 50) n`).Error)
	require.NoError(t, e.db.Exec("INSERT INTO password_resets (email) SELECT email FROM users").Error)
	var box mailbox
	errs := make([]error, 4)
	var wg sync.WaitGroup
	for i := range errs {
		wg.Go(func() { errs[i] = e.mailer(&box).SendPending(context.Background()) })
	}

	wg.Wait()
	require.NoError(t, errors.Join(errs...))
	sent := map[string]int{}
	for _, l := range box.letters {
		sent[l.to]++
	}

	require.Len(t, sent, 50)
	require.Len(t, box.letters, 50)
}

// Всё сразу с одним аккаунтом: никто не зависает и не отвечает 500.
func TestResetDB_ConcurrentWithEverything(t *testing.T) {
	e := newEnv(t)
	for round := range 5 {
		u := e.newUser(t, fmt.Sprintf("anya%d@test.io", round))
		token := e.link(t, u.email)
		requests := []struct {
			path, token string
			body        map[string]any
		}{
			{"/auth/reset-password", "", resetBody(token, "new-password")},
			{"/auth/forgot-password", "", map[string]any{"email": u.email}},
			{"/auth/password", u.token, newPassword("password123", "changed-password")},
			{"/auth/delete-account", u.token, map[string]any{"password": "password123"}},
			{"/auth/login", "", map[string]any{"email": u.email, "password": "password123"}},
		}
		got := make([]resp, len(requests))
		errs := make([]error, len(requests)+1)
		var wg sync.WaitGroup
		for i, r := range requests {
			wg.Go(func() { got[i], errs[i] = e.doRequest("POST", r.path, r.token, nil, r.body) })
		}

		wg.Go(func() { errs[len(requests)] = e.mailer(&mailbox{}).SendPending(context.Background()) })
		wg.Wait()
		require.NoError(t, errors.Join(errs...))
		for i, r := range got {
			require.Less(t, r.status, 500, "%s: %s", requests[i].path, r.body)
		}
	}
}
