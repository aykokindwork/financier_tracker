package apperr

import "time"

type Kind int

const (
	KindInternal Kind = iota
	KindInvalid
	KindUnauthorized
	KindForbidden
	KindNotFound
	KindConflict
	KindPayloadTooLarge
	KindUnavailable
	KindTooManyRequests
)

// Error безопасна для клиента: Code и Message уходят в ответ как есть.
// Контекст для логов добавляйте через fmt.Errorf("...: %w", err).
type Error struct {
	Kind    Kind
	Code    string
	Message string
}

func (e *Error) Error() string {
	return e.Code + ": " + e.Message
}

func New(
	kind Kind,
	code,
	message string,
) *Error {
	return &Error{
		Kind:    kind,
		Code:    code,
		Message: message,
	}
}

// RetryLater это отказ, после которого стоит попробовать снова через After.
type RetryLater struct {
	Cause *Error
	After time.Duration
}

func (e *RetryLater) Error() string { return e.Cause.Error() }

func (e *RetryLater) Unwrap() error { return e.Cause }

// TooManyAttempts: попытки кончились, следующая будет через wait.
func TooManyAttempts(wait time.Duration) error {
	return &RetryLater{Cause: ErrTooManyAttempts, After: wait}
}
