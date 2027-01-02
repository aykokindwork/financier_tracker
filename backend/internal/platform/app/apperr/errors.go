package apperr

// Общие (используются на всех уровнях)
var (
	ErrNotFound      = New(KindNotFound, "not_found", "resource not found")
	ErrAlreadyExists = New(KindConflict, "already_exists", "resource already exists")
)

// Auth
var (
	ErrUnauthorized = New(KindUnauthorized, "unauthorized", "unauthorized")
	// Сессия уже закрыта, нужно войти заново.
	ErrRefreshReused      = New(KindUnauthorized, "refresh_token_reused", "refresh token was already used, log in again")
	ErrInvalidCredentials = New(KindUnauthorized, "invalid_credentials", "invalid credentials")
	ErrCrossOrigin        = New(KindForbidden, "cross_origin", "request came from another site")
	// 403, а не 401: сессия жива, выходить из аккаунта не нужно.
	ErrWrongPassword   = New(KindForbidden, "wrong_password", "current password is wrong")
	ErrPasswordTooLong = New(KindInvalid, "password_too_long", "password must be at most 72 bytes")
	ErrTooManyAttempts = New(KindTooManyRequests, "too_many_attempts", "too many attempts, try again later")
	ErrResetInvalid    = New(KindInvalid, "reset_link_invalid", "reset link is invalid or expired, request a new one")
)

// Accounts / Categories
var (
	ErrInvalidName = New(KindInvalid, "invalid_name", "name must not be blank")
	ErrOpeningDate = New(KindInvalid, "invalid_opening_date", "date must be a finished day, yesterday (UTC) or earlier")

	ErrAccountInUse  = New(KindConflict, "account_in_use", "account has transactions, delete them first")
	ErrCategoryInUse = New(KindConflict, "category_in_use", "category has transactions, delete them or move them to another category first")
)

// Transactions
var (
	ErrInvalidAmount        = New(KindInvalid, "invalid_amount", "amount must be greater than zero")
	ErrInvalidDay           = New(KindInvalid, "invalid_day", "from and to must be dates like 2027-01-31")
	ErrInvalidMoment        = New(KindInvalid, "invalid_request", "from and to must be a day (YYYY-MM-DD) or a time (RFC3339)")
	ErrInvalidPeriod        = New(KindInvalid, "invalid_period", "from must not be after to")
	ErrPeriodRequired       = New(KindInvalid, "period_required", "send either month or both from and to")
	ErrExportPeriodRequired = New(KindInvalid, "period_required", "with currency both from and to are required")
	ErrPeriodTooLong        = New(KindInvalid, "period_too_long", "period must not be longer than one year")
	ErrAccountNotFound      = New(KindNotFound, "account_not_found", "account not found")
	ErrCategoryNotFound     = New(KindNotFound, "category_not_found", "category not found")
	ErrCategoryKind         = New(KindInvalid, "category_kind_mismatch", "new category must have the same kind as the transaction")
	ErrNothingToUpdate      = New(KindInvalid, "nothing_to_update", "send at least one of: category_id, amount, occurred_at, description, transfer_account_id")
	ErrTransferSame         = New(KindInvalid, "transfer_same_account", "transfer needs two different accounts")
	ErrTransferCurrency     = New(KindInvalid, "transfer_currency_mismatch", "both accounts must have the same currency")
	ErrRememberCategory     = New(KindInvalid, "remember_without_category", "remember requires category_id")
	ErrNothingToRemember    = New(KindInvalid, "nothing_to_remember", "transaction has no description, remember is not possible")
)

// Дубли
var ErrNotDuplicates = New(KindInvalid, "not_duplicates", "these transactions do not look like duplicates")

// Экспорт
var (
	ErrExportInProgress = New(KindTooManyRequests, "export_in_progress", "your previous exports are still downloading, try again later")
	ErrExportTooLarge   = New(KindInvalid, "export_too_large", "too many transactions for one file, choose a shorter period")
	ErrExportBusy       = New(KindUnavailable, "export_busy", "too many exports right now, try again later")
)

// Budgets
var ErrBudgetKind = New(KindInvalid, "budget_needs_expense", "budget is only for expense categories")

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
	ErrFileRequired = New(KindInvalid, "file_required", "multipart field 'file' is required")
	ErrFileTooLarge = New(KindPayloadTooLarge, "file_too_large", "file is too large")
)

// CSV import: строки (попадают в отчёт импорта)
var (
	ErrRowMalformed       = New(KindInvalid, "malformed_row", "row is not valid csv (check quotes)")
	ErrRowUnknownAccount  = New(KindInvalid, "unknown_account", "account with this name does not exist")
	ErrRowUnknownCategory = New(KindInvalid, "unknown_category", "category with this name does not exist")
)

// Kaspi import
var (
	ErrKaspiInvalidFile     = New(KindInvalid, "kaspi_invalid_file", "file is not a Kaspi Gold pdf statement")
	ErrKaspiUnsupported     = New(KindInvalid, "kaspi_unsupported", "only Kaspi Gold statements in Russian, Kazakh or English are supported")
	ErrKaspiAccountID       = New(KindInvalid, "invalid_account_id", "account_id must be a positive integer")
	ErrKaspiAccountCurrency = New(KindInvalid, "invalid_account_currency", "account currency must be KZT")
	ErrKaspiDryRun          = New(KindInvalid, "invalid_dry_run", "dry_run must be true or false")
	ErrKaspiTotalsMismatch  = New(KindInvalid, "kaspi_totals_mismatch", "operations do not match statement totals, nothing was saved; use dry_run=true for details")
	ErrDefaultCategoryKind  = New(KindConflict, "default_category_kind", "categories 'Без категории' and 'Переводы' must be expense, 'Другие доходы' must be income")
)

// Kaspi import: строки (попадают в отчёт импорта)
var (
	ErrKaspiRowMalformed = New(KindInvalid, "malformed_row", "row must have date, amount and operation type")
	ErrKaspiRowDate      = New(KindInvalid, "invalid_occurred_at", "date must be DD.MM.YY")
	ErrKaspiRowAmount    = New(KindInvalid, "invalid_amount", "amount must look like '- 1 234,56 ₸'")
)

// События из Kafka: по виду ошибки consumer решает, повторять ли обработку
var (
	ErrEventInvalid       = New(KindInvalid, "event_invalid", "event is malformed")
	ErrEventUnknownType   = New(KindInvalid, "event_unknown_type", "event type is unknown")
	ErrStorageRejected    = New(KindInvalid, "storage_rejected", "storage rejected the data")
	ErrStorageUnavailable = New(KindUnavailable, "storage_unavailable", "storage is temporarily unavailable")
)

// Письма
var (
	ErrMailRejected    = New(KindInvalid, "mail_rejected", "mail server rejected the message")
	ErrMailUnavailable = New(KindUnavailable, "mail_unavailable", "mail server is temporarily unavailable")
)

// Команда cmd/dlq
var (
	ErrDLQUsage = New(KindInvalid, "dlq_usage", "usage: dlq list|replay -topic <name>.dlq [-force]")
	ErrDLQTopic = New(KindInvalid, "dlq_topic", "topic name must end with .dlq")
)

// Pagination errors:
var (
	ErrInvalidCursor    = New(KindInvalid, "invalid_cursor", "cursor is invalid")
	ErrCursorWithOffset = New(KindInvalid, "cursor_with_offset", "use either cursor or offset")
)

var (
	ErrRateUnavailable  = New(KindUnavailable, "rate_unavailable", "exchange rate is unavailable")
	ErrInvalidRateQuery = New(KindInvalid, "invalid_rate_query", "from and to must be 3 capital letters")
	ErrRateUnknown      = New(KindNotFound, "rate_unknown_currency", "there is no rate for this currency")
	ErrRatesPeriod      = New(KindInvalid, "invalid_rates_period", "from and to must be YYYY-MM-DD, at most 40 days, not before 2000-01-01")
)

// Сервис rates: ответы Нацбанка
var (
	ErrBankNoRates  = New(KindNotFound, "bank_no_rates", "bank has no rates for this date")
	ErrBankBadReply = New(KindUnavailable, "bank_bad_reply", "bank reply is not understood")
)

// Отчёт в одной валюте
var (
	ErrInvalidCurrency = New(KindInvalid, "invalid_currency", "currency must be 3 letters")
	ErrInvalidRateMode = New(KindInvalid, "invalid_rate_mode", "rate must be historical or current")
	ErrReportTooLarge  = New(KindInvalid, "report_too_large", "converted amount is too large")
)
