package ratesvc

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/aykokindwork/financier_tracker/internal/integration/ratesvc/fakebank"
	"github.com/aykokindwork/financier_tracker/internal/platform/app/apperr"
)

func date(s string) time.Time {
	d, err := time.Parse(dayLayout, s)
	if err != nil {
		panic(err)
	}

	return d
}

func TestParseBank(t *testing.T) {
	day := date("2026-12-31")
	xml := func(rates ...fakebank.Rate) string { return fakebank.XML(day, rates) }
	tests := map[string]struct {
		body string
		want DayRates
		err  error
	}{
		"units": {xml(fakebank.Rate{Code: "USD", Value: "452.45", Quant: "1"},
			fakebank.Rate{Code: "UZS", Value: "3.74", Quant: "100"},
			fakebank.Rate{Code: "IRR", Value: "2.23", Quant: "10000"},
			fakebank.Rate{Code: "EUR", Value: "500", Quant: "1"}),
			DayRates{"USD": "452.45", "UZS": "0.0374", "IRR": "0.000223", "EUR": "500"}, nil},
		"future date":      {xml(), nil, apperr.ErrBankNoRates},
		"json with 200":    {`{"code":500,"message":"Invalid format date"}`, nil, apperr.ErrBankBadReply},
		"html page":        {"<html><body>Технические работы</body></html>", nil, apperr.ErrBankBadReply},
		"another date":     {fakebank.XML(date("2026-12-30"), fakebank.Default(date("2026-12-30"))), nil, apperr.ErrBankBadReply},
		"cut in half":      {xml(fakebank.Rate{Code: "USD", Value: "452.45", Quant: "1"})[:150], nil, apperr.ErrBankBadReply},
		"zero":             {xml(fakebank.Rate{Code: "USD", Value: "0", Quant: "1"}), nil, apperr.ErrBankBadReply},
		"negative":         {xml(fakebank.Rate{Code: "USD", Value: "-5", Quant: "1"}), nil, apperr.ErrBankBadReply},
		"comma":            {xml(fakebank.Rate{Code: "USD", Value: "452,45", Quant: "1"}), nil, apperr.ErrBankBadReply},
		"no value":         {xml(fakebank.Rate{Code: "USD", Value: "", Quant: "1"}), nil, apperr.ErrBankBadReply},
		"zero quant":       {xml(fakebank.Rate{Code: "USD", Value: "1", Quant: "0"}), nil, apperr.ErrBankBadReply},
		"strange quant":    {xml(fakebank.Rate{Code: "USD", Value: "1", Quant: "3"}), nil, apperr.ErrBankBadReply},
		"strange code":     {xml(fakebank.Rate{Code: "usd", Value: "1", Quant: "1"}), nil, apperr.ErrBankBadReply},
		"one bad of three": {xml(append(fakebank.Default(day)[:2], fakebank.Rate{Code: "RUB", Value: "?", Quant: "1"})...), nil, apperr.ErrBankBadReply},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			got, err := parseBank([]byte(tt.body), day)
			require.ErrorIs(t, err, tt.err)
			require.Equal(t, tt.want, got)
		})
	}
}

func TestBank_Day(t *testing.T) {
	fake := fakebank.New(func(time.Time) []fakebank.Rate { return []fakebank.Rate{{Code: "USD", Value: "456.94", Quant: "1"}} })
	srv := fake.Serve()
	defer srv.Close()
	bank := NewBank(srv.URL + "/")

	got, err := bank.Day(context.Background(), date("2026-12-01"))
	require.NoError(t, err)
	require.Equal(t, DayRates{"USD": "456.94"}, got)
	require.Equal(t, []string{"01.12.2026"}, fake.Asked())

	fake.Fail(0, http.StatusInternalServerError)
	_, err = bank.Day(context.Background(), date("2026-12-01"))
	require.ErrorIs(t, err, apperr.ErrBankBadReply)
}
