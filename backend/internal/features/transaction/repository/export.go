package repository

import (
	"context"

	"github.com/aykokindwork/financier_tracker/internal/features/transaction/model"
)

// Export отдаёт операции по одной, от старых к новым, не загружая все в память.
// Запрос один, поэтому правки во время выгрузки в неё не попадают: ни пропусков, ни повторов.
func (r *TransactionRepository) Export(
	ctx context.Context,
	userID int64,
	p model.Period,
	write func(model.ExportRow) error,
) error {
	q := r.db.WithContext(ctx).Table("transactions t").
		Select("t.occurred_at, a.name, a.currency, t.kind, c.name, t.amount, t.description, ta.name").
		Joins("JOIN accounts a ON a.id = t.account_id").
		Joins("JOIN categories c ON c.id = t.category_id").
		Joins("LEFT JOIN accounts ta ON ta.id = t.transfer_account_id").
		Where("t.user_id = ? AND t.deleted_at IS NULL", userID)
	if p.From != nil {
		q = q.Where("t.occurred_at >= ?", *p.From)
	}

	if p.To != nil {
		q = q.Where("t.occurred_at < ?", *p.To)
	}

	rows, err := q.Order("t.occurred_at, t.id").Rows()
	if err != nil {
		return err
	}
	defer rows.Close()

	for rows.Next() {
		var e model.ExportRow
		err := rows.Scan(&e.OccurredAt, &e.Account, &e.Currency, &e.Kind, &e.Category, &e.Amount,
			&e.Description, &e.TransferAccount)
		if err != nil {
			return err
		}

		if err := write(e); err != nil {
			return err
		}
	}

	return rows.Err() // без этого обрыв посередине выглядел бы как конец списка
}

// HasOtherCurrency: есть ли у человека счета не в currency. Закрытые тоже считаем: их операции попадают в файл.
func (r *TransactionRepository) HasOtherCurrency(ctx context.Context, userID int64, currency string) (bool, error) {
	var found bool
	err := r.db.WithContext(ctx).
		Raw("SELECT EXISTS (SELECT 1 FROM accounts WHERE user_id = ? AND currency <> ?)", userID, currency).
		Scan(&found).Error
	return found, err
}
