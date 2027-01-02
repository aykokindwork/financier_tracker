package kaspifile

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/aykokindwork/financier_tracker/internal/platform/app/apperr"
	"github.com/aykokindwork/financier_tracker/internal/platform/testutil"
)

func parsePages(t *testing.T, pages []testutil.PDFPage) (Statement, error) {
	t.Helper()
	b := testutil.BuildPDF(pages)
	return Parse(bytes.NewReader(b), int64(len(b)))
}

// replaceText меняет один текст выдуманной выписки.
func replaceText(t *testing.T, pages []testutil.PDFPage, from, to string) {
	t.Helper()
	for _, p := range pages {
		for i := range p.Texts {
			if p.Texts[i].Text == from {
				p.Texts[i].Text = to
				return
			}
		}
	}
	t.Fatalf("text %q not found", from)
}

func day(d int) time.Time { return time.Date(2026, 12, d, 0, 0, 0, 0, time.UTC) }

func TestParse_Statement(t *testing.T) {
	st, err := parsePages(t, testutil.KaspiStatement())
	require.NoError(t, err)
	require.Empty(t, st.Errors)
	require.Equal(t, 1, st.Pending) // первая строка со значком, в операции не попала
	require.Equal(t, []Operation{
		{Row: 2, OccurredAt: day(4), Amount: -12000, Type: TypePurchase, Details: "Автобус"},
		{Row: 3, OccurredAt: day(4), Amount: -12000, Type: TypePurchase, Details: "Автобус"},
		{Row: 4, OccurredAt: day(2), Amount: -2000000, Type: TypeOwnAccount, Details: "Оплата кредита"},
		{Row: 5, OccurredAt: day(1), Amount: 100000000, Type: TypeTopUp, Details: "Зарплата"},
	}, st.Operations)
	require.Equal(t, &Totals{Expected: 97875975, Actual: 97875975, Match: true}, st.Totals)
}

func TestParse_BadRowsDoNotStopParsing(t *testing.T) {
	cases := map[string]struct {
		from, to string
		want     error
	}{
		"amount":  {"- 20 000,00 ₸", "- 20 000.00 ₸", apperr.ErrKaspiRowAmount},
		"date":    {"02.12.26", "32.12.26", apperr.ErrKaspiRowDate},
		"no date": {"02.12.26", "", apperr.ErrKaspiRowMalformed},
		"details": {"Оплата кредита", strings.Repeat("я", 501), apperr.ErrRowInvalidDescription},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			pages := testutil.KaspiStatement()
			replaceText(t, pages[1:], tc.from, tc.to)
			st, err := parsePages(t, pages)
			require.NoError(t, err)
			require.Equal(t, []RowError{{Row: 4, Err: tc.want}}, st.Errors)
			require.Len(t, st.Operations, 3)
			require.False(t, st.Totals.Match) // потерянная операция видна по итогам
		})
	}
}

func TestParse_WrappedDetails(t *testing.T) {
	pages := testutil.KaspiStatement()
	pages[1].Texts = append(pages[1].Texts, testutil.PDFText{X: 300, Y: 748, Text: "по договору"})
	st, err := parsePages(t, pages)
	require.NoError(t, err)
	require.Equal(t, "Оплата кредита по договору", st.Operations[2].Details)
	require.Equal(t, TypeOwnAccount, st.Operations[2].Type)
}

func TestParse_UnknownTypeIsKept(t *testing.T) {
	pages := testutil.KaspiStatement()
	replaceText(t, pages, "Пополнение", "Кэшбэк")
	st, err := parsePages(t, pages)
	require.NoError(t, err)
	require.Empty(t, st.Errors)
	require.Equal(t, TypeOther, st.Operations[3].Type)
	require.False(t, st.Totals.Match) // общая сумма та же, но «Пополнения» не сошлись
}

func TestParse_NoSummary(t *testing.T) {
	pages := testutil.KaspiStatement()
	replaceText(t, pages, "Краткое содержание операций по карте:", "Другой раздел")
	st, err := parsePages(t, pages)
	require.NoError(t, err)
	require.Nil(t, st.Totals)
	require.Len(t, st.Operations, 4)
}

func TestParse_NotAStatement(t *testing.T) {
	other := testutil.BuildPDF([]testutil.PDFPage{{Texts: []testutil.PDFText{{X: 40, Y: 700, Text: "Счёт за свет"}}}})
	valid := testutil.BuildPDF(testutil.KaspiStatement())
	for name, b := range map[string][]byte{
		"empty":     {},
		"csv":       []byte("occurred_at,account,category,amount,description\n"),
		"other pdf": other,
		"truncated": valid[:len(valid)/2],
		"broken":    bytes.ReplaceAll(valid, []byte(" Tm "), []byte(" Td ")), // библиотека паникует
	} {
		t.Run(name, func(t *testing.T) {
			_, err := Parse(bytes.NewReader(b), int64(len(b)))
			require.ErrorIs(t, err, apperr.ErrKaspiInvalidFile)
		})
	}
}

func TestParse_OtherLanguage(t *testing.T) {
	pages := testutil.KaspiStatement()
	replaceText(t, pages, "Дата", "Date")
	_, err := parsePages(t, pages)
	require.ErrorIs(t, err, apperr.ErrKaspiUnsupported)
}

func TestParseAmount(t *testing.T) {
	for in, want := range map[string]int64{
		"+ 0,00 ₸":                0,
		"- 0,01 ₸":                -1,
		"+ 1 240 928,76 ₸":        124092876,
		"-\u00a015\u00a0290,00 ₸": -1529000, // неразрывные пробелы
	} {
		got, err := parseAmount(in)
		require.NoError(t, err, in)
		require.Equal(t, want, got, in)
	}

	for _, in := range []string{"", "10,00 ₸", "+ 10 ₸", "+ 10,0 ₸", "+ 10,00 $", "+ 99999999999999999999,00 ₸"} {
		_, err := parseAmount(in)
		require.Error(t, err, in)
	}
}

// Язык меняет только детали: операции и ключи должны быть одинаковыми.
func TestParse_Languages(t *testing.T) {
	want := []Operation{
		{Row: 2, OccurredAt: day(4), Amount: -12000, Type: TypePurchase},
		{Row: 3, OccurredAt: day(3), Amount: -5000000, Type: TypePurchase},
		{Row: 4, OccurredAt: day(3), Amount: -5000000, Type: TypeWithdrawal},
		{Row: 5, OccurredAt: day(2), Amount: -100000, Type: TypeTransfer},
		{Row: 6, OccurredAt: day(2), Amount: -2000000, Type: TypeOwnAccount},
		{Row: 7, OccurredAt: day(1), Amount: 100000000, Type: TypeTopUp},
	}
	for _, lang := range []string{"ru", "en", "kk"} {
		t.Run(lang, func(t *testing.T) {
			b := testutil.KaspiStatementIn(lang)
			st, err := Parse(bytes.NewReader(b), int64(len(b)))
			require.NoError(t, err)
			require.Empty(t, st.Errors)
			require.Equal(t, 1, st.Pending)
			require.Equal(t, &Totals{Expected: 87864000, Actual: 87864000, Match: true}, st.Totals)
			require.Equal(t, &Period{Opening: 0, From: day(1), To: day(5)}, st.Period)
			require.Equal(t, Keys(1, want), Keys(1, st.Operations))
			for i := range st.Operations {
				require.NotEmpty(t, st.Operations[i].Details)
				st.Operations[i].Details = ""
			}
			require.Equal(t, want, st.Operations)
		})
	}
}

// Остатку без дат или с несошедшимися итогами верить нельзя.
func TestPeriod_NotTrusted(t *testing.T) {
	good := summary{balances: []int64{5, 7}, days: []time.Time{day(1), day(5)}}
	require.NotNil(t, period(good, &Totals{Match: true}))
	require.Nil(t, period(good, &Totals{}))
	require.Nil(t, period(good, nil))
	for _, days := range [][]time.Time{{{}, day(5)}, {day(1), {}}, {day(5), day(1)}} {
		require.Nil(t, period(summary{balances: good.balances, days: days}, &Totals{Match: true}))
	}
}

// Настоящие выписки есть только на машине разработчика, в CI тест пропускается.
// Содержимое не печатаем: сравниваем только признаки и количества.
func TestParse_RealStatements(t *testing.T) {
	files, err := filepath.Glob("../../../../testdata/private/*.pdf")
	require.NoError(t, err)
	if len(files) == 0 {
		t.Skip("no private statements")
	}

	for i, name := range files {
		b, err := os.ReadFile(name)
		require.NoError(t, err)
		st, err := Parse(bytes.NewReader(b), int64(len(b)))
		require.NoError(t, err)
		require.Zero(t, len(st.Errors), "row errors")
		require.True(t, st.Totals != nil && st.Totals.Match, "totals must match")
		require.True(t, st.Period != nil, "opening balance and dates must be found")

		other := 0
		for _, op := range st.Operations {
			if op.Type == TypeOther {
				other++
			}
		}
		t.Logf("file %d: operations=%d pending=%d unknown types=%d", i+1, len(st.Operations), st.Pending, other)
	}
}
