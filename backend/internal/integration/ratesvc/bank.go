package ratesvc

import (
	"context"
	"encoding/xml"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/aykokindwork/financier_tracker/internal/platform/app/apperr"
)

const (
	bankDayLayout = "02.01.2006"
	maxBankReply  = 1 << 20
)

var (
	codeRe  = regexp.MustCompile(`^[A-Z]{3}$`)
	valueRe = regexp.MustCompile(`^[0-9]{1,12}(\.[0-9]{1,6})?$`)
	quantRe = regexp.MustCompile(`^10{0,6}$`) // 1, 10, 100...
)

// Bank забирает официальные курсы Нацбанка Казахстана.
type Bank struct {
	baseURL string
	http    *http.Client
}

func NewBank(baseURL string) *Bank {
	return &Bank{baseURL: strings.TrimSuffix(baseURL, "/"), http: &http.Client{Timeout: 10 * time.Second}}
}

type bankReply struct {
	Date  string `xml:"date"`
	Items []struct {
		Code  string `xml:"title"`
		Value string `xml:"description"`
		Quant string `xml:"quant"`
	} `xml:"item"`
}

// Day возвращает курсы на дату. ErrBankNoRates: банк ответил, но курсов на неё нет.
func (b *Bank) Day(ctx context.Context, day time.Time) (DayRates, error) {
	q := url.Values{"fdate": {day.Format(bankDayLayout)}}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, b.baseURL+"/rss/get_rates.cfm?"+q.Encode(), nil)
	if err != nil {
		return nil, err
	}

	res, err := b.http.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%w: status %d", apperr.ErrBankBadReply, res.StatusCode)
	}

	body, err := io.ReadAll(io.LimitReader(res.Body, maxBankReply))
	if err != nil {
		return nil, err
	}

	return parseBank(body, day)
}

// parseBank разбирает ответ. Код 200 у банка ещё не значит успех: на неверную дату
// приходит JSON с ошибкой, на будущую пустой список.
func parseBank(body []byte, day time.Time) (DayRates, error) {
	var reply bankReply
	if err := xml.Unmarshal(body, &reply); err != nil {
		return nil, fmt.Errorf("%w: %w", apperr.ErrBankBadReply, err)
	}

	if reply.Date != day.Format(bankDayLayout) {
		return nil, fmt.Errorf("%w: asked for %s, got %q", apperr.ErrBankBadReply, day.Format(bankDayLayout), reply.Date)
	}

	if len(reply.Items) == 0 {
		return nil, apperr.ErrBankNoRates
	}

	out := DayRates{}
	for _, it := range reply.Items {
		value, err := perUnit(it.Value, it.Quant)
		if err != nil || !codeRe.MatchString(it.Code) {
			// День целиком не принимаем: сохранённый курс потом не перепроверяется.
			return nil, fmt.Errorf("%w: %q value %q per %q", apperr.ErrBankBadReply, it.Code, it.Value, it.Quant)
		}

		out[it.Code] = value
	}

	return out, nil
}

// perUnit переводит курс за quant единиц в курс за одну: 3.74 за 100 это 0.0374.
func perUnit(value, quant string) (string, error) {
	if !valueRe.MatchString(value) || !quantRe.MatchString(quant) {
		return "", apperr.ErrBankBadReply
	}

	v, _ := new(big.Rat).SetString(value) // формат уже проверен
	q, _ := new(big.Rat).SetString(quant)
	if v.Sign() <= 0 {
		return "", apperr.ErrBankBadReply
	}

	return decimal(v.Quo(v, q)), nil
}

// decimal печатает дробь десятичным числом: до 12 знаков, без лишних нулей.
func decimal(r *big.Rat) string {
	s := strings.TrimRight(r.FloatString(12), "0")
	return strings.TrimSuffix(s, ".")
}
