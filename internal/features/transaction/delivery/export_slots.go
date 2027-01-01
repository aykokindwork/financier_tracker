package delivery

import (
	"context"
	"sync"
	"time"

	"github.com/aykokindwork/financier_tracker/internal/platform/app/apperr"
)

const (
	maxExports      = 5                // выгрузок одновременно на всё приложение
	exportWait      = 2 * time.Second  // сколько ждать свободного места
	exportSendLimit = 10 * time.Minute // сколько можно скачивать готовый файл
)

// exportSlots ограничивает место на диске: каждая выгрузка держит там файл, пока его не скачают.
// Одному человеку хватает одной, иначе он занял бы все места.
type exportSlots struct {
	mu    sync.Mutex
	users map[int64]struct{}
	max   int
	wait  time.Duration
}

func newExportSlots(size int, wait time.Duration) *exportSlots {
	return &exportSlots{users: map[int64]struct{}{}, max: size, wait: wait}
}

// take занимает место и возвращает функцию, которая его освобождает. Немного ждёт: прошлая выгрузка
// того же человека могла закончиться только что.
func (s *exportSlots) take(ctx context.Context, userID int64) (release func(), err error) {
	ctx, cancel := context.WithTimeout(ctx, s.wait)
	defer cancel()
	for {
		if err = s.try(userID); err == nil {
			return func() { s.release(userID) }, nil
		}

		select {
		case <-ctx.Done():
			return nil, err
		case <-time.After(50 * time.Millisecond):
		}
	}
}

func (s *exportSlots) try(userID int64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, busy := s.users[userID]; busy {
		return &apperr.RetryLater{Cause: apperr.ErrExportInProgress, After: 10 * time.Second}
	}

	if len(s.users) >= s.max {
		return &apperr.RetryLater{Cause: apperr.ErrExportBusy, After: 10 * time.Second}
	}

	s.users[userID] = struct{}{}
	return nil
}

func (s *exportSlots) release(userID int64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.users, userID)
}
