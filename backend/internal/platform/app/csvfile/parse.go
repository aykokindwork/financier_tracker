package csvfile

import (
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/aykokindwork/financier_tracker/internal/platform/app/apperr"
)

const maxDescriptionLen = 500

var Header = []string{"occurred_at", "account", "category", "amount", "description"}

type Row struct {
	Line        int
	OccurredAt  time.Time
	Account     string
	Category    string
	Amount      int64
	Description string
}

func ValidateHeader(rec []string) error {
	if len(rec) == 1 && strings.Contains(rec[0], ";") {
		return apperr.ErrCSVWrongDelimiter
	}

	if len(rec) != len(Header) {
		return fmt.Errorf("expected %d columns, got %d: %w", len(Header), len(rec), apperr.ErrCSVInvalidHeader)
	}

	for i, want := range Header {
		got := rec[i]
		if i == 0 {
			got = strings.TrimPrefix(got, "\ufeff") // BOM, который добавляет Excel
		}

		if strings.ToLower(strings.TrimSpace(got)) != want {
			return fmt.Errorf("column %d must be %q, got %q: %w", i+1, want, rec[i], apperr.ErrCSVInvalidHeader)
		}
	}

	return nil
}

// ParseRow разбирает одну запись и возвращает первую найденную ошибку (всегда *apperr.Error).
// Переданный срез не изменяется.
func ParseRow(line int, rec []string) (Row, error) {
	if len(rec) != len(Header) {
		return Row{}, apperr.ErrRowInvalidColumns
	}

	occurredRaw := strings.TrimSpace(rec[0])
	account := strings.TrimSpace(rec[1])
	category := strings.TrimSpace(rec[2])
	amountRaw := strings.TrimSpace(rec[3])
	description := strings.TrimSpace(rec[4])

	occurred, err := parseOccurredAt(occurredRaw)
	if err != nil {
		return Row{}, apperr.ErrRowInvalidOccurredAt
	}

	if account == "" {
		return Row{}, apperr.ErrRowInvalidAccount
	}

	if category == "" {
		return Row{}, apperr.ErrRowInvalidCategory
	}

	amount, err := ParseAmount(amountRaw)
	if err != nil {
		return Row{}, err
	}

	if utf8.RuneCountInString(description) > maxDescriptionLen {
		return Row{}, apperr.ErrRowInvalidDescription
	}

	return Row{
		Line:        line,
		OccurredAt:  occurred,
		Account:     account,
		Category:    category,
		Amount:      amount,
		Description: description,
	}, nil
}

func parseOccurredAt(s string) (time.Time, error) {
	if t, err := time.Parse(time.RFC3339, s); err == nil {
		return t.UTC(), nil
	}

	return time.Parse("2006-01-02", s) // полночь UTC
}
