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

// CSV import
var (
	ErrCSVInvalidHeader  = New(KindInvalid, "csv_invalid_header", "csv header must be: occurred_at,account,category,amount,description")
	ErrCSVWrongDelimiter = New(KindInvalid, "csv_wrong_delimiter", "csv delimiter must be a comma, not a semicolon")
)

// CSV file
var (
	ErrRowInvalidColumns     = New(KindInvalid, "invalid_columns", "row must have exactly 5 columns")
	ErrRowInvalidOccurredAt  = New(KindInvalid, "invalid_occurred_at", "occurred_at must be YYYY-MM-DD or RFC3339 (like 2026-12-20T10:30:00Z)")
	ErrRowInvalidAccount     = New(KindInvalid, "invalid_account", "account must not be empty")
	ErrRowInvalidCategory    = New(KindInvalid, "invalid_category", "category must not be empty")
	ErrRowInvalidDescription = New(KindInvalid, "invalid_description", "description must be at most 500 characters")
	ErrAmountFormat          = New(KindInvalid, "invalid_amount", "amount must be a positive number with up to 2 decimals (like 12.50)")
	ErrAmountTooLarge        = New(KindInvalid, "invalid_amount", "amount is too large")
)

// CSV import: запрос
var (
	ErrFileRequired = New(KindInvalid, "file_required", "multipart field 'file' with a csv file is required")
	ErrFileTooLarge = New(KindPayloadTooLarge, "file_too_large", "file is too large")
)

// CSV import: строки (попадают в отчёт импорта)
var (
	ErrRowMalformed       = New(KindInvalid, "malformed_row", "row is not valid csv (check quotes)")
	ErrRowUnknownAccount  = New(KindInvalid, "unknown_account", "account with this name does not exist")
	ErrRowUnknownCategory = New(KindInvalid, "unknown_category", "category with this name does not exist")
)

// Pagination errors:
var (
	ErrInvalidCursor    = New(KindInvalid, "invalid_cursor", "cursor is invalid")
	ErrCursorWithOffset = New(KindInvalid, "cursor_with_offset", "use either cursor or offset")
)

var (
	ErrRateUnavailable  = New(KindUnavailable, "rate_unavailable", "exchange rate is unavailable")
	ErrInvalidRateQuery = New(KindInvalid, "invalid_rate_query", "from and to must be 3 capital letters")
)
