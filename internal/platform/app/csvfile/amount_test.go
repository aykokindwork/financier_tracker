package csvfile

import (
	"fmt"
	"math"
	"testing"

	"github.com/aykokindwork/financier_tracker/internal/platform/app/apperr"
	"github.com/stretchr/testify/require"
)

func TestParseAmount_Valid(t *testing.T) {
	cases := map[string]int64{
		"12.50":                1250,
		"12.5":                 1250,
		"12":                   1200,
		"0.01":                 1,
		"0.99":                 99,
		"1000000":              100000000,
		" 7.00 ":               700,
		"007.10":               710,
		"92233720368547758.07": math.MaxInt64, // граница int64
	}
	for in, want := range cases {
		t.Run(in, func(t *testing.T) {
			got, err := ParseAmount(in)
			require.NoError(t, err)
			require.Equal(t, want, got)
		})
	}
}

func TestParseAmount_Invalid(t *testing.T) {
	cases := map[string]error{
		"":                     apperr.ErrAmountFormat,
		"   ":                  apperr.ErrAmountFormat,
		"abc":                  apperr.ErrAmountFormat,
		"12,50":                apperr.ErrAmountFormat, // запятая как разделитель не поддерживается
		"-5":                   apperr.ErrAmountFormat,
		"+5":                   apperr.ErrAmountFormat,
		"1e3":                  apperr.ErrAmountFormat,
		"1 000":                apperr.ErrAmountFormat,
		"1,250.00":             apperr.ErrAmountFormat,
		".5":                   apperr.ErrAmountFormat,
		"12.":                  apperr.ErrAmountFormat,
		"12.345":               apperr.ErrAmountFormat,
		"12.5.1":               apperr.ErrAmountFormat,
		"$12":                  apperr.ErrAmountFormat,
		"NaN":                  apperr.ErrAmountFormat,
		"١٢":                   apperr.ErrAmountFormat, // арабские цифры
		"0":                    apperr.ErrInvalidAmount,
		"0.00":                 apperr.ErrInvalidAmount,
		"92233720368547758.08": apperr.ErrAmountTooLarge, // ровно на копейку больше int64
		"99999999999999999999": apperr.ErrAmountTooLarge,
	}
	for in, want := range cases {
		t.Run(in, func(t *testing.T) {
			_, err := ParseAmount(in)
			require.ErrorIs(t, err, want)
		})
	}
}

func TestParseAmount_RoundTrip(t *testing.T) {
	for _, cents := range []int64{1, 9, 10, 99, 100, 101, 1250, 999999999, math.MaxInt64} {
		s := fmt.Sprintf("%d.%02d", cents/100, cents%100)
		got, err := ParseAmount(s)
		require.NoError(t, err, s)
		require.Equal(t, cents, got, s)
	}
}
