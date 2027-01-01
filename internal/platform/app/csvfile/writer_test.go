package csvfile

import (
	"math"
	"math/big"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestWriter(t *testing.T) {
	var b strings.Builder
	w, err := NewWriter(&b, "a", "b")
	require.NoError(t, err)
	require.NoError(t, w.Write("Кофе; \"Бариста\"", "две\nстроки"))
	require.NoError(t, w.Flush())
	require.Equal(t, "\ufeffa;b\r\n\"Кофе; \"\"Бариста\"\"\";\"две\r\nстроки\"\r\n", b.String())
}

func TestText(t *testing.T) {
	for in, want := range map[string]string{
		"":                "",
		"Кофе":            "Кофе",
		"2+2":             "2+2",
		"=1+1":            "'=1+1",
		"+7 701 000 0000": "'+7 701 000 0000",
		"-скидка":         "'-скидка",
		"@shop":           "'@shop",
		"\t=1+1":          "'\t=1+1",
		"\r=1+1":          "'\r=1+1",
	} {
		require.Equal(t, want, Text(in))
	}
}

func TestFormatAmount(t *testing.T) {
	for in, want := range map[int64]string{
		1: "0,01", 10: "0,10", 100: "1,00", 80050: "800,50", math.MaxInt64: "92233720368547758,07",
	} {
		require.Equal(t, want, FormatAmount(in))
	}
}

func TestFormatRate(t *testing.T) {
	for in, want := range map[string]string{
		"1": "1", "500": "500", "510.25": "510,25", "0.0374": "0,0374", "1/3": "0,333333333333", "100.5": "100,5",
	} {
		r, ok := new(big.Rat).SetString(in)
		require.True(t, ok)
		require.Equal(t, want, FormatRate(r))
	}

	require.Equal(t, "0,01", FormatNumber(big.NewRat(1, 200), 2)) // ровно половина: вверх
	require.Equal(t, "1000000,00", FormatNumber(big.NewRat(1000000, 1), 2))
}
