package service

import (
	"context"
	"time"

	accountmodel "github.com/aykokindwork/financier_tracker/internal/features/account/model"
	transactionmodel "github.com/aykokindwork/financier_tracker/internal/features/transaction/model"
	"github.com/aykokindwork/financier_tracker/internal/platform/app/apperr"
)

var ctx = context.Background()

const owner = int64(10)

// Эмулирует ownership-фильтр репозитория: чужое = ErrNotFound.
func (f fakeAccounts) OfferOpening(
	ctx context.Context, userID, id, amount int64, date time.Time,
) (accountmodel.Account, bool, error) {
	a, err := f.GetByID(ctx, userID, id)
	return a.WithStatement(amount, date), true, err
}

func (*fakeImportRepo) SumByAccount(context.Context, int64, int64, time.Time, time.Time) (int64, error) {
	return 0, nil
}

func (*fakeImportRepo) CandidatesNear(context.Context, int64, int64, time.Time, time.Time, []int64) ([]transactionmodel.Candidate, error) {
	return nil, nil
}

func (*fakeImportRepo) IgnoredPairs(context.Context, int64) ([]transactionmodel.PairIDs, error) {
	return nil, nil
}

type fakeAccounts map[int64]accountmodel.Account

func (f fakeAccounts) GetByID(_ context.Context, userID, id int64) (accountmodel.Account, error) {
	a, ok := f[id]
	if !ok || a.UserID != userID {
		return accountmodel.Account{}, apperr.ErrNotFound
	}

	return a, nil
}
