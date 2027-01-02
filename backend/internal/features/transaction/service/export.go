package service

import (
	"context"
	"io"
	"math/big"
	"time"

	ratemodel "github.com/aykokindwork/financier_tracker/internal/features/rate/model"
	"github.com/aykokindwork/financier_tracker/internal/features/transaction/model"
	"github.com/aykokindwork/financier_tracker/internal/platform/app/csvfile"
)

// Export готовит выгрузку операций в CSV и возвращает функцию, которая её запишет. Курсы загружаются
// заранее: пока их ждём, не заняты ни соединение с базой, ни место в очереди на сборку файлов.
func (s *TransactionService) Export(
	ctx context.Context, userID int64, q model.ExportQuery,
) (write func(io.Writer) error, err error) {
	header := []string{"date", "account", "currency", "type", "category", "amount", "description", "transfer_account"}
	if q.Currency == "" {
		return func(dst io.Writer) error { return s.export(ctx, userID, q.Period, dst, header, nil) }, nil
	}

	rates, err := s.exportRates(ctx, userID, q)
	if err != nil {
		return nil, err
	}

	header = append(header, "rate", "rate_date", "amount_"+q.Currency)
	return func(dst io.Writer) error { return s.export(ctx, userID, q.Period, dst, header, rates) }, nil
}

func (s *TransactionService) export(
	ctx context.Context, userID int64, p model.Period, dst io.Writer, header []string, rates *exportRates,
) error {
	w, err := csvfile.NewWriter(dst, header...)
	if err != nil {
		return err
	}

	err = s.repo.Export(ctx, userID, p, func(r model.ExportRow) error {
		account, kind, category, transferTo := r.Account, r.Kind, r.Category, ""
		if r.TransferAccount != nil {
			// У перевода account это всегда откуда, transfer_account куда. Категория у него служебная.
			transferTo, category = *r.TransferAccount, ""
			if kind == "income" {
				account, transferTo = transferTo, account
			}

			kind = "transfer"
		}

		cells := []string{
			r.OccurredAt.UTC().Format("2006-01-02"), csvfile.Text(account), r.Currency, kind,
			csvfile.Text(category), csvfile.FormatAmount(r.Amount), csvfile.Text(r.Description), csvfile.Text(transferTo),
		}
		if rates != nil {
			cells = append(cells, rates.cells(r)...)
		}

		return w.Write(cells...)
	})
	if err != nil {
		return err
	}

	return w.Flush()
}

// exportRates переводит строки файла в одну валюту.
type exportRates struct {
	currency string
	book     ratemodel.Book
	known    map[rateKey]exportRate // у операций одного дня курс общий
}

type rateKey struct{ day, currency string }

type exportRate struct {
	value      *big.Rat // nil: курса нет
	text, date string
}

func (s *TransactionService) exportRates(ctx context.Context, userID int64, q model.ExportQuery) (*exportRates, error) {
	out := &exportRates{currency: q.Currency, known: map[rateKey]exportRate{}}
	needed, err := s.repo.HasOtherCurrency(ctx, userID, q.Currency)
	if err != nil || !needed {
		return out, err
	}

	var months []time.Time
	for day := *q.Period.From; day.Before(*q.Period.To); day = day.AddDate(0, 0, 1) {
		if len(months) == 0 || day.Day() == 1 {
			months = append(months, day)
		}
	}

	out.book, err = s.rates.Load(ctx, months)
	return out, err
}

// cells это курс, его дата и сумма по нему. Курса нет: ячейки пустые, остальная строка на месте.
func (e *exportRates) cells(r model.ExportRow) []string {
	if r.Currency == e.currency {
		return []string{"1", "", csvfile.FormatAmount(r.Amount)}
	}

	day := r.OccurredAt.UTC()
	key := rateKey{day.Format(ratemodel.DayLayout), r.Currency}
	rate, ok := e.known[key]
	if !ok {
		rate = e.find(day, r.Currency)
		e.known[key] = rate
	}

	if rate.value == nil {
		return []string{"", "", ""}
	}

	amount := new(big.Rat).Mul(big.NewRat(r.Amount, 100), rate.value)
	return []string{rate.text, rate.date, csvfile.FormatNumber(amount, 2)}
}

func (e *exportRates) find(day time.Time, currency string) exportRate {
	table, rateDay, ok := e.book.On(day)
	if !ok {
		return exportRate{}
	}

	value, ok := table.Cross(rateDay, currency, e.currency)
	if !ok {
		return exportRate{}
	}

	return exportRate{value: value, text: csvfile.FormatRate(value), date: rateDay}
}
