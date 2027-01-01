package csvfile

import (
	"math"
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
