// Package backoff считает растущие паузы между повторами.
package backoff

import (
	"context"
	"math/rand/v2"
	"time"
)

type Policy struct {
	Base time.Duration // пауза после первой неудачи
	Max  time.Duration // потолок: дальше пауза не растёт
}

// Delay возвращает паузу после неудачной попытки attempt, счёт с 1.
// Пауза удваивается до потолка. Половина постоянная, половина случайная (jitter),
// поэтому повтора совсем без ожидания не бывает.
func (p Policy) Delay(attempt int) time.Duration {
	d := p.full(attempt)
	return d/2 + rand.N(d/2+1) // +1: rand.N паникует от нуля
}

// AtMax сообщает, что пауза после этой попытки уже упёрлась в потолок.
func (p Policy) AtMax(attempt int) bool {
	return p.full(attempt) == p.Max
}

// full это пауза до jitter.
func (p Policy) full(attempt int) time.Duration {
	d := p.Base
	for i := 1; i < attempt && d < p.Max; i++ {
		d *= 2
	}

	return min(d, p.Max)
}

// Wait ждёт паузу. Если ctx отменён, сразу возвращает его ошибку.
func (p Policy) Wait(ctx context.Context, attempt int) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(p.Delay(attempt)):
		return nil
	}
}
