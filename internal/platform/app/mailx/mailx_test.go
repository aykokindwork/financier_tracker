package mailx

import (
	"bufio"
	"context"
	"io"
	"mime"
	"mime/quotedprintable"
	"net"
	"net/mail"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/aykokindwork/financier_tracker/internal/platform/app/apperr"
)

// fakeServer принимает одно письмо. replies задаёт ответы на команды, остальные получают 250.
func fakeServer(t *testing.T, replies map[string]string) (addr string, got <-chan string) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	t.Cleanup(func() { _ = ln.Close() })
	letters := make(chan string, 1)
	go func() {
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		defer conn.Close()

		in := bufio.NewReader(conn)
		say := func(s string) { _, _ = io.WriteString(conn, s+"\r\n") }
		say("220 ready")
		for {
			line, err := in.ReadString('\n')
			if err != nil {
				return
			}

			cmd, _, _ := strings.Cut(strings.TrimSpace(line), " ")
			reply := replies[cmd]
			switch {
			case reply != "":
				say(reply)
			case cmd == "DATA":
				say("354 go")
				var letter strings.Builder
				for line != ".\r\n" {
					if line, err = in.ReadString('\n'); err != nil {
						return
					}

					letter.WriteString(line)
				}

				letters <- strings.TrimSuffix(letter.String(), ".\r\n")
				say("250 ok")
			default:
				say("250 ok")
			}
		}
	}()
	return ln.Addr().String(), letters
}

func send(t *testing.T, cfg Config) error {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	cfg.From = "no-reply@finance.test"
	link := "https://example.com/reset-password#token=" + strings.Repeat("a", 90)
	return New(cfg).Send(ctx, "anya@b.com", "Сброс пароля", "Здравствуйте!\n\n"+link+"\n")
}

func TestSend(t *testing.T) {
	addr, got := fakeServer(t, nil)
	require.NoError(t, send(t, Config{Addr: addr}))

	m, err := mail.ReadMessage(strings.NewReader(<-got))
	require.NoError(t, err)
	require.Equal(t, "anya@b.com", m.Header.Get("To"))
	require.Equal(t, "no-reply@finance.test", m.Header.Get("From"))
	require.Regexp(t, `^<\w+@finance\.test>$`, m.Header.Get("Message-ID"))
	_, err = m.Header.Date()
	require.NoError(t, err)
	subject, err := new(mime.WordDecoder).DecodeHeader(m.Header.Get("Subject"))
	require.NoError(t, err)
	require.Equal(t, "Сброс пароля", subject)

	text, err := io.ReadAll(quotedprintable.NewReader(m.Body))
	require.NoError(t, err)
	require.Contains(t, string(text), "Здравствуйте!")
	require.Contains(t, string(text), "#token="+strings.Repeat("a", 90)) // длинная ссылка не порвалась
}

func TestSend_Errors(t *testing.T) {
	for name, tc := range map[string]struct {
		replies map[string]string
		want    error
	}{
		"no such mailbox": {map[string]string{"RCPT": "550 anya@b.com unknown"}, apperr.ErrMailRejected},
		"try later":       {map[string]string{"RCPT": "451 anya@b.com busy"}, apperr.ErrMailUnavailable},
		"refused content": {map[string]string{"DATA": "554 anya@b.com spam"}, apperr.ErrMailRejected},
	} {
		t.Run(name, func(t *testing.T) {
			addr, _ := fakeServer(t, tc.replies)
			err := send(t, Config{Addr: addr})
			require.ErrorIs(t, err, tc.want)
			require.NotContains(t, err.Error(), "anya@b.com") // ошибка попадёт в логи
		})
	}
}

// Неверные настройки отправителя не повод выбрасывать письма: их поправят, и письма уйдут.
func TestSend_OurMistakeIsNotRejection(t *testing.T) {
	addr, _ := fakeServer(t, map[string]string{"MAIL": "550 sender is not allowed"})
	err := send(t, Config{Addr: addr})
	require.Error(t, err)
	require.NotErrorIs(t, err, apperr.ErrMailRejected)
}

func TestSend_ServerIsSilent(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	defer ln.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	start := time.Now()
	require.Error(t, New(Config{Addr: ln.Addr().String(), From: "a@b.c"}).Send(ctx, "x@y.z", "s", "t"))
	require.Less(t, time.Since(start), 2*time.Second)
}
