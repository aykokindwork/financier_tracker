package csvfile

import (
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/aykokindwork/financier_tracker/internal/platform/app/apperr"
)

func TestValidateHeader(t *testing.T) {
	valid := [][]string{
		{"occurred_at", "account", "category", "amount", "description"},
		{" Occurred_At ", "ACCOUNT", "Category", " amount", "description "},
		{"\ufeffoccurred_at", "account", "category", "amount", "description"}, // BOM от Excel
	}
	for _, h := range valid {
		require.NoError(t, ValidateHeader(h), "%q", h)
	}

	invalid := map[string]struct {
		header []string
		want   error
	}{
		"semicolon delimiter": {[]string{"occurred_at;account;category;amount;description"}, apperr.ErrCSVWrongDelimiter},
		"too few columns":     {[]string{"occurred_at", "account", "category", "amount"}, apperr.ErrCSVInvalidHeader},
		"too many columns":    {[]string{"occurred_at", "account", "category", "amount", "description", "extra"}, apperr.ErrCSVInvalidHeader},
		"wrong order":         {[]string{"account", "occurred_at", "category", "amount", "description"}, apperr.ErrCSVInvalidHeader},
		"wrong name":          {[]string{"occurred_at", "account", "category", "sum", "description"}, apperr.ErrCSVInvalidHeader},
		"empty":               {[]string{}, apperr.ErrCSVInvalidHeader},
	}
	for name, tc := range invalid {
		t.Run(name, func(t *testing.T) {
			require.ErrorIs(t, ValidateHeader(tc.header), tc.want)
		})
	}
}

func TestParseRow_Valid(t *testing.T) {
	row, err := ParseRow(7, []string{"2026-12-20", " Card ", "Food", "12.50", " milk "})

	require.NoError(t, err)
	require.Equal(t, 7, row.Line)
	require.Equal(t, time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC), row.OccurredAt)
	require.Equal(t, "Card", row.Account, "пробелы обрезаются")
	require.Equal(t, "Food", row.Category)
	require.EqualValues(t, 1250, row.Amount)
	require.Equal(t, "milk", row.Description)
}

func TestParseRow_RFC3339IsConvertedToUTC(t *testing.T) {
	row, err := ParseRow(2, []string{"2026-12-20T10:30:00+05:00", "Card", "Food", "1", ""})

	require.NoError(t, err)
	require.Equal(t, time.Date(2026, 12, 20, 5, 30, 0, 0, time.UTC), row.OccurredAt)
	require.Equal(t, "UTC", row.OccurredAt.Location().String())
	require.Empty(t, row.Description, "пустое описание допустимо")
}

func TestParseRow_DoesNotMutateInput(t *testing.T) {
	rec := []string{" 2026-12-20 ", " Card ", " Food ", " 1 ", " x "}
	orig := append([]string(nil), rec...)

	_, err := ParseRow(2, rec)

	require.NoError(t, err)
	require.Equal(t, orig, rec)
}

func TestParseRow_Errors(t *testing.T) {
	long := strings.Repeat("я", 501) // считаем символы, а не байты
	cases := []struct {
		name string
		rec  []string
		want error
	}{
		{"too few columns", []string{"2026-12-20", "Card", "Food", "1"}, apperr.ErrRowInvalidColumns},
		{"too many columns", []string{"2026-12-20", "Card", "Food", "1", "x", "y"}, apperr.ErrRowInvalidColumns},
		{"empty date", []string{"", "Card", "Food", "1", ""}, apperr.ErrRowInvalidOccurredAt},
		{"russian date format", []string{"20.12.2026", "Card", "Food", "1", ""}, apperr.ErrRowInvalidOccurredAt},
		{"empty account", []string{"2026-12-20", "  ", "Food", "1", ""}, apperr.ErrRowInvalidAccount},
		{"empty category", []string{"2026-12-20", "Card", "", "1", ""}, apperr.ErrRowInvalidCategory},
		{"comma amount", []string{"2026-12-20", "Card", "Food", "12,50", ""}, apperr.ErrAmountFormat},
		{"zero amount", []string{"2026-12-20", "Card", "Food", "0", ""}, apperr.ErrInvalidAmount},
		{"long description", []string{"2026-12-20", "Card", "Food", "1", long}, apperr.ErrRowInvalidDescription},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := ParseRow(42, tc.rec)
			require.ErrorIs(t, err, tc.want)
		})
	}
}

func TestParseRow_ReportsFirstErrorOnly(t *testing.T) {
	_, err := ParseRow(3, []string{"bad-date", "", "", "abc", ""})

	require.ErrorIs(t, err, apperr.ErrRowInvalidOccurredAt)
}
