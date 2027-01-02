package service

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
)

// ForgotPassword ставит в очередь письмо со ссылкой. Ответ не зависит от того, есть ли такая почта.
func (s *AuthService) ForgotPassword(ctx context.Context, ip, email string) error {
	email = normalizeEmail(email)
	if err := s.resetLimit.take(ip, email); err != nil {
		return err
	}

	if err := s.repo.RequestReset(ctx, email); err != nil {
		s.resetLimit.giveBack(ip, email)
		return err
	}

	return nil
}

// ResetPassword задаёт новый пароль по коду из письма. Код одноразовый.
func (s *AuthService) ResetPassword(ctx context.Context, ip, token, password string) error {
	hash := hashResetToken(token)
	// Сначала код, потом bcrypt: он дорогой, и случайными кодами можно было бы занять процессор.
	email, err := s.repo.FindReset(ctx, hash)
	if err != nil {
		return err
	}

	passwordHash, err := hashPassword(password)
	if err != nil {
		return err
	}

	if err := s.repo.ResetPassword(ctx, hash, passwordHash); err != nil {
		return err
	}

	s.limit.forgive(ip, email) // попытки со старым паролем не мешают войти с новым
	return nil
}

// newResetToken: 32 случайных байта не перебрать, поэтому медленный bcrypt для кода не нужен, хватает SHA-256.
func newResetToken() (token string, hash []byte) {
	b := make([]byte, 32)
	_, _ = rand.Read(b) // ошибки не бывает: без случайных чисел программа остановится сама
	token = base64.RawURLEncoding.EncodeToString(b)
	return token, hashResetToken(token)
}

func hashResetToken(token string) []byte {
	sum := sha256.Sum256([]byte(token))
	return sum[:]
}
