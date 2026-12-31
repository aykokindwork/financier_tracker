package service

import (
	"context"

	accountmodel "github.com/aykokindwork/financier_tracker/internal/features/account/model"
	"github.com/aykokindwork/financier_tracker/internal/platform/app/apperr"
)

var ctx = context.Background()

const owner = int64(10)

// Эмулирует ownership-фильтр репозитория: чужое = ErrNotFound.
type fakeAccounts map[int64]accountmodel.Account

func (f fakeAccounts) GetByID(_ context.Context, userID, id int64) (accountmodel.Account, error) {
	a, ok := f[id]
	if !ok || a.UserID != userID {
		return accountmodel.Account{}, apperr.ErrNotFound
	}

	return a, nil
}
