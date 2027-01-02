package model

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"strings"
	"time"

	"github.com/aykokindwork/financier_tracker/internal/platform/app/apperr"
)

const maxKeyLen = 255

// RequestHash это отпечаток тела запроса: по нему видно, что под старым ключом прислали другую операцию.
func RequestHash(t Transaction) string {
	occurred := ""
	if !t.OccurredAt.IsZero() {
		occurred = t.OccurredAt.UTC().Format(time.RFC3339Nano)
	}

	payload, _ := json.Marshal(struct {
		AccountID   int64  `json:"a"`
		CategoryID  int64  `json:"c"`
		Amount      int64  `json:"m"`
		OccurredAt  string `json:"o"`
		Description string `json:"d"`
		Transfer    *int64 `json:"t,omitempty"` // у обычных операций отпечаток прежний, старые ключи работают
	}{t.AccountID, t.CategoryID, t.Amount, occurred, t.Description, t.TransferAccountID})
	sum := sha256.Sum256(payload)
	return hex.EncodeToString(sum[:])
}

// NormalizeKey проверяет Idempotency-Key.
func NormalizeKey(key string) (string, error) {
	key = strings.TrimSpace(key)
	switch {
	case key == "":
		return "", apperr.ErrIdempotencyKeyRequired
	case len(key) > maxKeyLen:
		return "", apperr.ErrIdempotencyKeyInvalid
	}

	return key, nil
}
