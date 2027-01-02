package breaker

import (
	"sync"
	"time"
)

type state int

const (
	closed state = iota
	open
	halfOpen
)

type Breaker struct {
	mu        sync.Mutex // им пользуются много горутин сразу
	state     state
	failures  int
	openedAt  time.Time
	threshold int
	cooldown  time.Duration
	now       func() time.Time // подменяется в тесте
}

func NewBreaker(threshold int, cooldown time.Duration) *Breaker {
	return &Breaker{
		threshold: threshold,
		cooldown:  cooldown,
		now:       time.Now,
	}
}

func (b *Breaker) Allow() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	switch b.state {
	case open:
		if b.now().Sub(b.openedAt) < b.cooldown {
			return false
		}

		b.state = halfOpen // этот запрос пробный
	case halfOpen:
		return false // пробный уже идёт
	}

	return true
}

func (b *Breaker) Success() {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.state == open {
		return // запоздалый ответ: запрос начался ещё до открытия
	}

	b.state, b.failures = closed, 0
}

func (b *Breaker) Failure() {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.state == open {
		return // запоздалая неудача не должна начинать паузу заново
	}

	b.failures++
	if b.state == halfOpen || b.failures >= b.threshold {
		b.state, b.openedAt = open, b.now()
	}
}

// IsOpen: запросы сейчас не пропускаются.
func (b *Breaker) IsOpen() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.state != closed
}

// Cancel: пробный запрос отменён, пусть следующий попробует снова.
func (b *Breaker) Cancel() {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.state == halfOpen {
		b.state = open
	}
}
