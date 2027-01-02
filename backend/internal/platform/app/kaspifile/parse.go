// Package kaspifile разбирает PDF-выписку Kaspi Gold.
package kaspifile

import (
	"io"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/aykokindwork/financier_tracker/internal/platform/app/apperr"
)

const maxDescriptionLen = 500

// Левые границы колонок в пунктах PDF (ширина страницы 595).
const (
	amountColumn  = 100.0
	typeColumn    = 190.0
	detailsColumn = 295.0

	summaryAmountColumn = 200.0
	summaryEnd          = 315.0 // правее начинается другая таблица, про лимиты

	maxWrapGap = 20.0 // продолжение ячейки не дальше одной строки (16 пунктов)
)

var dateRe = regexp.MustCompile(`^[0-9]{2}\.[0-9]{2}\.[0-9]{2}$`)

// Operation это одна подтверждённая операция.
type Operation struct {
	Row        int // номер строки в таблице операций, с 1
	OccurredAt time.Time
	Amount     int64 // тиыны: плюс это приход, минус расход
	Type       Type
	Details    string
}

type RowError struct {
	Row int
	Err error // всегда *apperr.Error
}

// Totals сравнивает операции с итогами из шапки выписки.
type Totals struct {
	Expected int64 // остаток на конец минус остаток на начало
	Actual   int64 // сумма разобранных операций вместе с заблокированными
	Match    bool  // сошлась и общая сумма, и суммы по видам операций
}

// Period это дни выписки и остаток до первой её операции.
type Period struct {
	Opening  int64
	From, To time.Time
}

type Statement struct {
	Operations []Operation
	Pending    int // заблокированные суммы: банк их ещё не подтвердил, в Operations их нет
	Errors     []RowError
	Totals     *Totals // nil, если итогов в выписке нет
	Period     *Period // nil, если остатку на начало верить нельзя
}

// Parse читает выписку. Ошибка всегда *apperr.Error: это не выписка Kaspi Gold или язык не поддерживается.
func Parse(src io.ReaderAt, size int64) (Statement, error) {
	lines, err := readLines(src, size)
	if err != nil {
		return Statement{}, err
	}

	return parseLines(lines)
}

func parseLines(lines []line) (Statement, error) {
	if !isKaspiGold(lines) {
		return Statement{}, apperr.ErrKaspiInvalidFile
	}

	header, lang, ok := findTable(lines)
	if !ok {
		return Statement{}, apperr.ErrKaspiUnsupported
	}

	st := Statement{}
	sums := map[Type]int64{}
	for i, r := range tableRows(lines[header+1:], lang) {
		op, err := parseRow(i+1, r, lang)
		if err != nil {
			st.Errors = append(st.Errors, RowError{Row: i + 1, Err: err})
			continue
		}

		sums[op.Type] += op.Amount
		if r.pending {
			st.Pending++
			continue
		}

		st.Operations = append(st.Operations, op)
	}

	s := parseSummary(lines[:header], lang)
	st.Totals = compare(s, sums)
	st.Period = period(s, st.Totals)
	return st, nil
}

func isKaspiGold(lines []line) bool {
	var bank, gold bool
	for _, l := range lines {
		for _, c := range l.cells {
			bank = bank || strings.Contains(c.text, "Kaspi Bank")
			gold = gold || strings.Contains(c.text, "Kaspi Gold")
		}
	}

	return bank && gold
}

// rawRow это строка таблицы: текст по колонкам, ещё не разобранный.
type rawRow struct {
	date, amount, typ, details string
	pending                    bool
}

func (r *rawRow) add(c cell) {
	field := &r.date
	switch {
	case c.x >= detailsColumn:
		field = &r.details
	case c.x >= typeColumn:
		field = &r.typ
	case c.x >= amountColumn:
		field = &r.amount
	}

	*field = strings.TrimSpace(*field + " " + c.text)
}

// tableRows собирает строки таблицы, склеивает переносы и пропускает колонтитулы и сноски.
func tableRows(lines []line, lang language) []rawRow {
	var rows []rawRow
	var prev *line // последняя строка файла, относящаяся к таблице
	for i := range lines {
		l := &lines[i]
		first := l.cells[0]
		switch {
		case lang.isTableHeader(*l):
			prev = nil
		case dateRe.MatchString(first.text) || len(l.cells) >= 3:
			// Три ячейки без даты это испорченная операция: parseRow вернёт по ней ошибку.
			r := rawRow{pending: l.icon}
			for _, c := range l.cells {
				r.add(c)
			}
			rows = append(rows, r)
			prev = l
		case prev != nil && first.x >= typeColumn && l.page == prev.page && prev.y-l.y <= maxWrapGap:
			// «Перевод на свой» / «счет»: продолжение предыдущей строки.
			for _, c := range l.cells {
				rows[len(rows)-1].add(c)
			}
			prev = l
		default:
			prev = nil
		}
	}

	return rows
}

func parseRow(n int, r rawRow, lang language) (Operation, error) {
	if r.date == "" || r.amount == "" || r.typ == "" {
		return Operation{}, apperr.ErrKaspiRowMalformed
	}

	// Время в выписке не указано. Берём полночь UTC, как в CSV: отчёты считают месяц
	// по UTC, и полночь по Алматы увела бы операции 1-го числа в прошлый месяц.
	date, err := time.Parse("02.01.06", r.date)
	if err != nil {
		return Operation{}, apperr.ErrKaspiRowDate
	}

	amount, err := parseAmount(r.amount)
	if err != nil {
		return Operation{}, err
	}

	if amount == 0 {
		return Operation{}, apperr.ErrInvalidAmount
	}

	details := r.details
	if details == "" {
		details = r.typ
	}

	if utf8.RuneCountInString(details) > maxDescriptionLen {
		return Operation{}, apperr.ErrRowInvalidDescription
	}

	return Operation{
		Row:        n,
		OccurredAt: date,
		Amount:     amount,
		Type:       lang.typeOf(r.typ),
		Details:    details,
	}, nil
}
