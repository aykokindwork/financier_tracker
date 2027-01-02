// Package mailx отправляет письма по SMTP. Этот протокол понимают все почтовые сервисы.
package mailx

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/tls"
	"errors"
	"fmt"
	"mime"
	"mime/quotedprintable"
	"net"
	"net/smtp"
	"net/textproto"
	"strings"
	"time"

	"github.com/aykokindwork/financier_tracker/internal/platform/app/apperr"
)

type Config struct {
	Addr     string // host:port
	User     string // пусто: сервер не спрашивает пароль
	Password string
	From     string
}

type Sender struct {
	cfg Config
}

func New(cfg Config) *Sender {
	return &Sender{cfg: cfg}
}

// Send отправляет письмо. ErrMailRejected: сервер не принимает его для этого адресата, повторять бесполезно.
// Время ограничивает ctx.
func (s *Sender) Send(ctx context.Context, to, subject, text string) error {
	msg, err := s.message(to, subject, text)
	if err != nil {
		return err
	}

	c, err := s.connect(ctx)
	if err != nil {
		return err
	}
	defer c.Close()

	if err := c.Mail(s.cfg.From); err != nil {
		return fmt.Errorf("smtp from: %w", err)
	}

	if err := c.Rcpt(to); err != nil {
		return rejected("smtp to", err)
	}

	w, err := c.Data()
	if err != nil {
		return rejected("smtp data", err)
	}

	if _, err := w.Write(msg); err != nil {
		return fmt.Errorf("smtp data: %w", err)
	}

	if err := w.Close(); err != nil {
		return rejected("smtp data", err)
	}

	_ = c.Quit() // письмо уже принято
	return nil
}

func (s *Sender) connect(ctx context.Context) (*smtp.Client, error) {
	host, _, err := net.SplitHostPort(s.cfg.Addr)
	if err != nil {
		return nil, fmt.Errorf("smtp address: %w", err)
	}

	conn, err := (&net.Dialer{}).DialContext(ctx, "tcp", s.cfg.Addr)
	if err != nil {
		return nil, fmt.Errorf("smtp connect: %w", err)
	}

	if deadline, ok := ctx.Deadline(); ok {
		_ = conn.SetDeadline(deadline)
	}

	c, err := smtp.NewClient(conn, host)
	if err != nil {
		_ = conn.Close()
		return nil, fmt.Errorf("smtp hello: %w", err)
	}

	if err := s.login(c, host); err != nil {
		_ = c.Close()
		return nil, err
	}

	return c, nil
}

// login включает шифрование, если сервер его умеет. Без шифрования PlainAuth пароль не отправит.
func (s *Sender) login(c *smtp.Client, host string) error {
	if ok, _ := c.Extension("STARTTLS"); ok {
		if err := c.StartTLS(&tls.Config{ServerName: host, MinVersion: tls.VersionTLS12}); err != nil {
			return fmt.Errorf("smtp tls: %w", err)
		}
	}

	if s.cfg.User == "" {
		return nil
	}

	if err := c.Auth(smtp.PlainAuth("", s.cfg.User, s.cfg.Password, host)); err != nil {
		return fmt.Errorf("smtp auth: %w", err)
	}

	return nil
}

func (s *Sender) message(to, subject, text string) ([]byte, error) {
	var b bytes.Buffer
	_, domain, _ := strings.Cut(s.cfg.From, "@")
	for _, h := range [][2]string{
		{"From", s.cfg.From},
		{"To", to},
		{"Subject", mime.QEncoding.Encode("utf-8", subject)},
		{"Date", time.Now().Format(time.RFC1123Z)},
		{"Message-ID", "<" + rand.Text() + "@" + domain + ">"},
		{"MIME-Version", "1.0"},
		{"Content-Type", "text/plain; charset=utf-8"},
		{"Content-Transfer-Encoding", "quoted-printable"},
	} {
		b.WriteString(h[0] + ": " + h[1] + "\r\n")
	}

	b.WriteString("\r\n")
	w := quotedprintable.NewWriter(&b)
	if _, err := w.Write([]byte(text)); err != nil {
		return nil, err
	}

	if err := w.Close(); err != nil {
		return nil, err
	}

	return b.Bytes(), nil
}

// rejected: коды 5xx это окончательный отказ, 4xx просят повторить позже.
// Текст ответа не сохраняем: в нём бывает почта человека.
func rejected(step string, err error) error {
	var reply *textproto.Error
	if errors.As(err, &reply) && reply.Code >= 500 {
		return fmt.Errorf("%s: code %d: %w", step, reply.Code, apperr.ErrMailRejected)
	}

	if reply != nil {
		return fmt.Errorf("%s: code %d: %w", step, reply.Code, apperr.ErrMailUnavailable)
	}

	return fmt.Errorf("%s: %w", step, err)
}
