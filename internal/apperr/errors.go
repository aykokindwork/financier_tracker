package apperr

// Общие (используются на всех уровнях)
var (
	ErrNotFound      = New(KindNotFound, "not_found", "resource not found")
	ErrAlreadyExists = New(KindConflict, "already_exists", "resource already exists")
)

// Auth
var (
	ErrUnauthorized       = New(KindUnauthorized, "unauthorized", "unauthorized")
	ErrInvalidCredentials = New(KindUnauthorized, "invalid_credentials", "invalid credentials")
	ErrPasswordTooLong    = New(KindInvalid, "password_too_long", "password must be at most 72 bytes")
)

// Accounts / Categories
var (
	ErrInvalidName = New(KindInvalid, "invalid_name", "name must not be blank")
)

// Transactions
var (
	ErrInvalidAmount    = New(KindInvalid, "invalid_amount", "amount must be greater than zero")
	ErrInvalidPeriod    = New(KindInvalid, "invalid_period", "from must not be after to")
	ErrAccountNotFound  = New(KindNotFound, "account_not_found", "account not found")
	ErrCategoryNotFound = New(KindNotFound, "category_not_found", "category not found")
)

// Idempotency
var (
	ErrIdempotencyKeyRequired = New(KindInvalid, "idempotency_key_required", "Idempotency-Key header is required")
	ErrIdempotencyKeyInvalid  = New(KindInvalid, "idempotency_key_invalid", "Idempotency-Key must be 1-255 characters")
	ErrIdempotencyKeyReused   = New(KindConflict, "idempotency_key_reused", "Idempotency-Key was already used with a different request")
)
