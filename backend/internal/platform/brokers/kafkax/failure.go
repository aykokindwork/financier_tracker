package kafkax

import (
	"errors"

	"github.com/aykokindwork/financier_tracker/internal/platform/app/apperr"
)

// failure отвечает на вопрос «поможет ли повтор?».
type failure string

const (
	temporary failure = "temporary" // поможет время: база лежит. Ждём сколько нужно
	permanent failure = "permanent" // не поможет: событие битое. Не повторяем
	unknown   failure = "unknown"   // не знаем: пробуем несколько раз
)

func classify(err error) failure {
	var ae *apperr.Error
	if !errors.As(err, &ae) {
		return unknown
	}

	switch ae.Kind {
	case apperr.KindUnavailable:
		return temporary
	case apperr.KindInvalid, apperr.KindNotFound, apperr.KindConflict:
		return permanent
	default:
		return unknown
	}
}
