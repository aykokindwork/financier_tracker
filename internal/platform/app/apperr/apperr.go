package apperr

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
