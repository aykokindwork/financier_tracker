package csvfile

import (
	"encoding/csv"
	"fmt"
	"io"
	"math/big"
	"strings"
)

// Writer пишет CSV для Excel с русскими настройками: разделитель ";", дробная часть через запятую.
type Writer struct {
	w *csv.Writer
}

// NewWriter сразу пишет заголовок.
func NewWriter(dst io.Writer, header ...string) (*Writer, error) {
	if _, err := io.WriteString(dst, "\ufeff"); err != nil { // BOM: без него Excel испортит русские буквы
		return nil, err
	}

	w := csv.NewWriter(dst)
	w.Comma = ';'
	w.UseCRLF = true
	return &Writer{w: w}, w.Write(header)
}

func (w *Writer) Write(cells ...string) error { return w.w.Write(cells) }

// Flush нужно вызвать в конце: часть строк ещё в буфере.
func (w *Writer) Flush() error {
	w.w.Flush()
	return w.w.Error()
}

// Text готовит чужой текст: ячейку, которая начинается с этих знаков, Excel выполнил бы как формулу.
func Text(s string) string {
	if s != "" && strings.ContainsRune("=+-@\t\r\n", rune(s[0])) {
		return "'" + s
	}

	return s
}

// FormatNumber округляет до digits знаков, половина вверх.
func FormatNumber(r *big.Rat, digits int) string {
	return strings.Replace(r.FloatString(digits), ".", ",", 1)
}

// FormatRate: до 12 знаков без лишних нулей. Курс сума к доллару это 0,0000…, двух знаков мало.
func FormatRate(r *big.Rat) string {
	return strings.TrimRight(strings.TrimRight(FormatNumber(r, 12), "0"), ",")
}

// FormatAmount: 80050 это "800,50".
func FormatAmount(minor int64) string {
	return fmt.Sprintf("%d,%02d", minor/100, minor%100)
}
