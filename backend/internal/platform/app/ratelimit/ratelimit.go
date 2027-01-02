// Package ratelimit ограничивает число попыток. Счётчики живут в памяти процесса.
package ratelimit

import (
	"sync"
	"time"
)

// Limiter выдаёт каждому ключу ведро с жетонами: попытка забирает один, раз в every один возвращается.
type Limiter struct {
	size  float64
	every time.Duration

	mu      sync.Mutex
	buckets map[string]bucket
	cleanAt time.Time
}

type bucket struct {
	tokens float64
	at     time.Time // когда считали tokens
}

func New(size int, every time.Duration) *Limiter {
	return &Limiter{size: float64(size), every: every, buckets: map[string]bucket{}}
}

// Take забирает жетон. ok=false: ведро пустое, wait говорит, когда появится следующий.
func (l *Limiter) Take(key string) (wait time.Duration, ok bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := time.Now()
	l.clean(now)

	tokens := l.tokens(key, now)
	if tokens < 1 {
		return time.Duration((1 - tokens) * float64(l.every)), false
	}

	l.buckets[key] = bucket{tokens: tokens - 1, at: now}
	return 0, true
}

// Return возвращает один жетон.
func (l *Limiter) Return(key string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := time.Now()
	l.buckets[key] = bucket{tokens: min(l.size, l.tokens(key, now)+1), at: now}
}

// Reset наполняет ведро целиком.
func (l *Limiter) Reset(key string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.buckets, key)
}

func (l *Limiter) tokens(key string, now time.Time) float64 {
	b, ok := l.buckets[key]
	if !ok {
		return l.size
	}

	return min(l.size, b.tokens+float64(now.Sub(b.at))/float64(l.every))
}

// clean удаляет полные вёдра: они ничем не отличаются от отсутствующих. Иначе память росла бы вечно.
func (l *Limiter) clean(now time.Time) {
	if now.Before(l.cleanAt) {
		return
	}

	for key := range l.buckets {
		if l.tokens(key, now) >= l.size {
			delete(l.buckets, key)
		}
	}

	l.cleanAt = now.Add(l.every)
}
