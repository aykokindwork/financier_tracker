package service

import (
	"context"
	"io"

	"github.com/aykokindwork/financier_tracker/internal/features/transaction/model"
	"github.com/aykokindwork/financier_tracker/internal/platform/app/csvfile"
)

// Export пишет операции за период в CSV.
func (s *TransactionService) Export(ctx context.Context, userID int64, p model.Period, dst io.Writer) error {
	w, err := csvfile.NewWriter(dst,
		"date", "account", "currency", "type", "category", "amount", "description", "transfer_account")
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

		return w.Write(r.OccurredAt.UTC().Format("2006-01-02"), csvfile.Text(account), r.Currency, kind,
			csvfile.Text(category), csvfile.FormatAmount(r.Amount), csvfile.Text(r.Description), csvfile.Text(transferTo))
	})
	if err != nil {
		return err
	}

	return w.Flush()
}
