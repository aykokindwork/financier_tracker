package service

import (
	"context"
	"errors"

	categorymodel "github.com/aykokindwork/financier_tracker/internal/features/category/model"
	"github.com/aykokindwork/financier_tracker/internal/features/transaction/model"
	"github.com/aykokindwork/financier_tracker/internal/platform/app/apperr"
)

// transferCategory совпадает с категорией переводов из выписки Kaspi. В отчётах её сумм от переводов нет.
const transferCategory = "Переводы"

// CreateTransfer записывает перевод с t.AccountID на t.TransferAccountID.
func (s *TransactionService) CreateTransfer(
	ctx context.Context,
	userID int64,
	key string,
	t model.Transaction,
) (model.Transaction, bool, error) {
	key, err := model.NormalizeKey(key)
	if err != nil {
		return model.Transaction{}, false, err
	}

	if t.Amount <= 0 {
		return model.Transaction{}, false, apperr.ErrInvalidAmount
	}

	if err := s.checkTransfer(ctx, userID, t.AccountID, *t.TransferAccountID); err != nil {
		return model.Transaction{}, false, err
	}

	hash := model.RequestHash(t)
	want := categorymodel.Category{Name: transferCategory, Kind: categorymodel.CategoryKindExpense}
	found, err := s.categories.Ensure(ctx, userID, []categorymodel.Category{want})
	if err != nil {
		return model.Transaction{}, false, err
	}

	cat := found[transferCategory]
	if cat.Kind != want.Kind {
		return model.Transaction{}, false, apperr.ErrDefaultCategoryKind
	}

	t.CategoryID, t.Kind = cat.ID, cat.Kind
	return s.save(ctx, userID, key, hash, t)
}

// checkTransfer: оба счёта свои, разные и в одной валюте.
func (s *TransactionService) checkTransfer(ctx context.Context, userID, from, to int64) error {
	if from == to {
		return apperr.ErrTransferSame
	}

	var currencies [2]string
	for i, id := range []int64{from, to} {
		a, err := s.accounts.GetByID(ctx, userID, id)
		if errors.Is(err, apperr.ErrNotFound) {
			return apperr.ErrAccountNotFound
		}

		if err != nil {
			return err
		}

		currencies[i] = a.Currency
	}

	if currencies[0] != currencies[1] {
		return apperr.ErrTransferCurrency
	}

	return nil
}
