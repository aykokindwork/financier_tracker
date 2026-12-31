package kafkax

import (
	"context"
	"errors"
	"time"

	"github.com/segmentio/kafka-go"

	"github.com/aykokindwork/financier_tracker/internal/platform/app/backoff"
)

const coordinatorAttempts = 15 // примерно 10 секунд

var coordinatorBackoff = backoff.Policy{Base: 100 * time.Millisecond, Max: time.Second}

// waitCoordinator повторяет запрос, пока у группы нет координатора: узла Kafka, который хранит её позиции.
// Так бывает несколько секунд после запуска Kafka или смены узла. Другие ошибки возвращает сразу.
func waitCoordinator(ctx context.Context, request func() error) error {
	for attempt := 1; ; attempt++ {
		err := request()
		if !noCoordinator(err) || attempt == coordinatorAttempts {
			return err
		}

		if coordinatorBackoff.Wait(ctx, attempt) != nil {
			return err // причина полезнее, чем «context canceled»
		}
	}
}

func noCoordinator(err error) bool {
	return errors.Is(err, kafka.NotCoordinatorForGroup) ||
		errors.Is(err, kafka.GroupCoordinatorNotAvailable) ||
		errors.Is(err, kafka.GroupLoadInProgress)
}
