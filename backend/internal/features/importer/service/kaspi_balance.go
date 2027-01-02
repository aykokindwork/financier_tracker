package service

import (
	"context"

	accountmodel "github.com/aykokindwork/financier_tracker/internal/features/account/model"
	"github.com/aykokindwork/financier_tracker/internal/features/importer/model"
	"github.com/aykokindwork/financier_tracker/internal/platform/app/kaspifile"
)

// previewBalance показывает, что импорт сделает с балансом. В базу не пишет.
// unsaved это операции выписки, которых в базе ещё нет.
func (s *KaspiImportService) previewBalance(
	ctx context.Context, account accountmodel.Account, st kaspifile.Statement, unsaved []kaspifile.Operation,
) (*model.KaspiBalance, error) {
	if st.Period == nil {
		return nil, nil
	}

	date := st.Period.From.AddDate(0, 0, -1)
	taken := account.TakesStatement(date)
	if taken {
		account = account.WithStatement(st.Period.Opening, date)
	}

	return s.compareBalance(ctx, account, taken, st, unsaved)
}

// applyBalance ставит точку отсчёта из выписки, если счёт её принимает, и сверяет баланс.
func (s *KaspiImportService) applyBalance(
	ctx context.Context, userID, accountID int64, st kaspifile.Statement,
) (*model.KaspiBalance, error) {
	if st.Period == nil {
		return nil, nil
	}

	// Остаток на начало первого дня это то же, что на конец предыдущего.
	account, taken, err := s.accounts.OfferOpening(ctx, userID, accountID, st.Period.Opening, st.Period.From.AddDate(0, 0, -1))
	if err != nil {
		return nil, err
	}

	return s.compareBalance(ctx, account, taken, st, nil)
}

// compareBalance сравнивает остаток на конец последнего дня: по выписке и по нашим операциям.
// Заблокированные суммы не входят ни туда, ни туда: мы их не сохраняем.
func (s *KaspiImportService) compareBalance(
	ctx context.Context, account accountmodel.Account, taken bool, st kaspifile.Statement, unsaved []kaspifile.Operation,
) (*model.KaspiBalance, error) {
	if account.OpeningDate.After(st.Period.To) { // точка отсчёта позже выписки: наш баланс на тот день неизвестен
		return nil, nil
	}

	from := account.OpeningDate.AddDate(0, 0, 1)
	sum, err := s.repo.SumByAccount(ctx, account.UserID, account.ID, from, st.Period.To.AddDate(0, 0, 1))
	if err != nil {
		return nil, err
	}

	out := &model.KaspiBalance{
		Date: st.Period.To, Statement: st.Period.Opening, Account: *account.OpeningAmount + sum, OpeningUpdated: taken,
	}
	for _, op := range st.Operations {
		out.Statement += op.Amount
	}

	for _, op := range unsaved {
		if !op.OccurredAt.Before(from) {
			out.Account += op.Amount
		}
	}

	return out, nil
}
