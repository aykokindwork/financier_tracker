package csvfile

import (
	"math"
	"strconv"
	"strings"

	"github.com/aykokindwork/financier_tracker/internal/platform/app/apperr"
)

// ParseAmount переводит десятичную строку в минимальные единицы (копейки/центы)
func ParseAmount(s string) (int64, error) {
	s = strings.TrimSpace(s)
	whole, frac, hasDot := strings.Cut(s, ".")

	if !isDigits(whole) {
		return 0, apperr.ErrAmountFormat
	}

	if hasDot && (frac == "" || len(frac) > 2 || !isDigits(frac)) {
		return 0, apperr.ErrAmountFormat
	}

	for len(frac) < 2 {
		frac += "0"
	}

	f, _ := strconv.ParseInt(frac, 10, 64)
	w, err := strconv.ParseInt(whole, 10, 64)
	if err != nil || w > (math.MaxInt64-f)/100 {
		return 0, apperr.ErrAmountTooLarge
	}

	total := w*100 + f
	if total <= 0 {
		return 0, apperr.ErrInvalidAmount
	}

	return total, nil
}

// isDigits: непустая строка из ASCII-цифр (юникодные цифры и знаки не пропускаем).
func isDigits(s string) bool {
	if s == "" {
		return false
	}

	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}

	return true
}
