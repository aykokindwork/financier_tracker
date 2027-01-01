package service

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/aykokindwork/financier_tracker/internal/platform/app/apperr"
)

const (
	resetTTL    = 30 * time.Minute // срок кода, он же указан в письме
	resetRetry  = time.Minute      // через сколько повторить, если письмо не ушло
	resetGiveUp = time.Hour        // сколько всего пытаться
	sendTimeout = 15 * time.Second
)

const resetText = `Здравствуйте!

Кто-то запросил сброс пароля для этой почты. Чтобы задать новый пароль, откройте ссылку:

%s#token=%s

Ссылка действует 30 минут и срабатывает один раз. Новый запрос отменяет предыдущую ссылку.

Если это были не вы, ничего делать не нужно: пароль остался прежним.
`

type ResetQueue interface {
	CleanResets(ctx context.Context, giveUp time.Duration) error
	TakeReset(ctx context.Context, tokenHash []byte, ttl, retry time.Duration) (email string, err error)
	ResetSent(ctx context.Context, tokenHash []byte) error
	DropReset(ctx context.Context, tokenHash []byte) error
}

type MailSender interface {
	Send(ctx context.Context, to, subject, text string) error
}

// ResetMailer отправляет письма со ссылкой для сброса пароля.
type ResetMailer struct {
	queue ResetQueue
	mail  MailSender
	url   string // страница сайта, где задают новый пароль
}

func NewResetMailer(queue ResetQueue, mail MailSender, url string) *ResetMailer {
	return &ResetMailer{queue: queue, mail: mail, url: url}
}

// Run отправляет письма, пока не отменят ctx. Начатое письмо доводит до конца.
func (m *ResetMailer) Run(ctx context.Context) {
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for {
		if err := m.SendPending(ctx); err != nil {
			slog.Error("password reset mail", "err", err)
		}

		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// SendPending отправляет всё, что накопилось, и останавливается на первой ошибке.
func (m *ResetMailer) SendPending(ctx context.Context) error {
	if err := m.queue.CleanResets(ctx, resetGiveUp); err != nil {
		return ignoreStop(ctx, err)
	}

	for ctx.Err() == nil {
		more, err := m.sendNext(context.WithoutCancel(ctx))
		if err != nil || !more {
			return err
		}
	}

	return nil
}

// sendNext: код создаём прямо перед отправкой, поэтому в базе его никогда нет, только хеш.
// Хеш записываем до отправки: иначе письмо могло бы уйти с кодом, которого база не знает.
func (m *ResetMailer) sendNext(ctx context.Context) (more bool, err error) {
	ctx, cancel := context.WithTimeout(ctx, sendTimeout)
	defer cancel()
	token, hash := newResetToken()
	email, err := m.queue.TakeReset(ctx, hash, resetTTL, resetRetry)
	if err != nil || email == "" {
		return false, err
	}

	err = m.mail.Send(ctx, email, "Сброс пароля", fmt.Sprintf(resetText, m.url, token))
	if errors.Is(err, apperr.ErrMailRejected) { // такого ящика нет, повторять бесполезно
		slog.Warn("password reset mail", "err", err)
		return true, m.queue.DropReset(ctx, hash)
	}

	if err != nil {
		return false, err
	}

	return true, m.queue.ResetSent(ctx, hash)
}

// ignoreStop: при остановке приложения прерванный запрос это не ошибка.
func ignoreStop(ctx context.Context, err error) error {
	if ctx.Err() != nil {
		return nil
	}

	return err
}
