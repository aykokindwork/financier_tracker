package kaspifile

import (
	"math"
	"regexp"
	"strconv"
	"strings"

	"github.com/aykokindwork/financier_tracker/internal/platform/app/apperr"
)

var amountRe = regexp.MustCompile(`^([+-])([0-9]+),([0-9]{2})₸$`)

// parseAmount переводит «- 15 290,00 ₸» в тиыны со знаком: -1529000.
func parseAmount(s string) (int64, error) {
	m := amountRe.FindStringSubmatch(strings.Join(strings.Fields(s), ""))
	if m == nil {
		return 0, apperr.ErrKaspiRowAmount
	}

	whole, err := strconv.ParseInt(m[2], 10, 64)
	if err != nil || whole > (math.MaxInt64-99)/100 {
		return 0, apperr.ErrAmountTooLarge
	}

	frac, _ := strconv.ParseInt(m[3], 10, 64)
	total := whole*100 + frac
	if m[1] == "-" {
		return -total, nil
	}

	return total, nil
}
