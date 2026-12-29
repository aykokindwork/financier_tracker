package csvfile

import (
	"io"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/aykokindwork/financier_tracker/internal/platform/app/apperr"
)

func TestNewReader_HeaderErrors(t *testing.T) {
	cases := []struct {
		name string
		src  string
		want error
	}{
		{"empty file", "", apperr.ErrCSVInvalidHeader},
		{"wrong header", "a,b,c\n", apperr.ErrCSVInvalidHeader},
		{"semicolons", "occurred_at;account;category;amount;description\n", apperr.ErrCSVWrongDelimiter},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := NewReader(strings.NewReader(tc.src))
			require.ErrorIs(t, err, tc.want)
		})
	}
}

func TestReader_LinesAndRowErrors(t *testing.T) {
	src := "occurred_at,account,category,amount,description\n" +
		"2026-12-20,Card,Food,1,\"multi\nline\"\n" + // строки 2-3
		"\n" + // пустая строка пропускается (строка 4)
		"2026-12-21,Card,Food,abc,bad amount\n" + // строка 5
		"2026-12-22,Card,Food,3,bad\"quote\n" + // строка 6
		"2026-12-23,Card,Food,4,ok\n" // строка 7
	rd, err := NewReader(strings.NewReader(src))
	require.NoError(t, err)

	row, line, err := rd.Next()
	require.NoError(t, err)
	require.Equal(t, 2, line)
	require.Equal(t, "multi\nline", row.Description)

	_, line, err = rd.Next()
	require.ErrorIs(t, err, apperr.ErrAmountFormat)
	require.Equal(t, 5, line)

	_, line, err = rd.Next()
	require.ErrorIs(t, err, apperr.ErrRowMalformed)
	require.Equal(t, 6, line)

	row, line, err = rd.Next()
	require.NoError(t, err, "после битой строки чтение продолжается")
	require.Equal(t, 7, line)
	require.EqualValues(t, 400, row.Amount)

	_, _, err = rd.Next()
	require.ErrorIs(t, err, io.EOF)
}
