package service

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"log/slog"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/aykokindwork/financier_tracker/internal/features/auth/model"
	"github.com/aykokindwork/financier_tracker/internal/platform/app/apperr"
)

const (
	sessionTTL   = 30 * 24 * time.Hour // сколько сессия живёт без обновлений
	refreshGrace = 30 * time.Second
)

// Refresh меняет refresh-токен на новую пару. Токен одноразовый: если он пришёл второй раз, его,
// скорее всего, украли, и сессия закрывается. Повтор в течение refreshGrace это обрыв связи
// или вторая вкладка, он получает тот же новый токен.
func (s *AuthService) Refresh(ctx context.Context, token string) (model.Tokens, error) {
	// Токен это "номер сессии.секрет".
	id, secret, _ := strings.Cut(token, ".")
	session, err := uuid.Parse(id)
	if err != nil {
		return model.Tokens{}, apperr.ErrUnauthorized
	}

	id = session.String()
	next := s.nextRefreshSecret(id, secret)
	now := time.Now()
	userID, err := s.repo.RotateRefresh(ctx, model.Rotation{
		SessionID: id,
		OldHash:   hashRefreshSecret(secret),
		NewHash:   hashRefreshSecret(next),
		ExpiresAt: now.Add(sessionTTL),
		Grace:     refreshGrace,
	})
	if errors.Is(err, apperr.ErrRefreshReused) {
		slog.Warn("refresh token reused, session closed", "user_id", userID)
	}

	if err != nil {
		return model.Tokens{}, err
	}

	return s.tokens(userID, id, next, now)
}

func newRefreshSecret() string {
	b := make([]byte, 32)
	_, _ = rand.Read(b) // ошибки не бывает: без случайных чисел программа остановится сама
	return base64.RawURLEncoding.EncodeToString(b)
}

// nextRefreshSecret вычисляет следующий секрет из текущего. Он одинаковый для повторных запросов,
// поэтому одновременные обновления не мешают друг другу. Без ключа сервера его не вычислить.
func (s *AuthService) nextRefreshSecret(sessionID, secret string) string {
	mac := hmac.New(sha256.New, s.secret)
	mac.Write([]byte("refresh:" + sessionID + ":" + secret))
	return base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}

func hashRefreshSecret(secret string) []byte {
	sum := sha256.Sum256([]byte(secret))
	return sum[:]
}
