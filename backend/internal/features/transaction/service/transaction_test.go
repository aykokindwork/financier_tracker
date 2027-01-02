package service

import (
	"testing"
	"time"

	categorymodel "github.com/aykokindwork/financier_tracker/internal/features/category/model"
	"github.com/aykokindwork/financier_tracker/internal/features/transaction/model"
	"github.com/aykokindwork/financier_tracker/internal/platform/app/apperr"
	"github.com/stretchr/testify/require"
)

const owner = int64(10)

func newTxService() (*TransactionService, *fakeTxRepo) {
	repo := &fakeTxRepo{}
	accounts := fakeAccounts{
		1: {ID: 1, UserID: owner},
		2: {ID: 2, UserID: 99}, // чужой
	}
	cats := fakeCategories{
		1: {ID: 1, UserID: owner, Kind: categorymodel.CategoryKindExpense},
		2: {ID: 2, UserID: owner, Kind: categorymodel.CategoryKindIncome},
		3: {ID: 3, UserID: 99, Kind: categorymodel.CategoryKindExpense}, // чужая
	}
	return NewTransactionService(repo, accounts, cats, nil), repo
}

func TestTransactionCreate_RejectsNonPositiveAmount(t *testing.T) {
	for _, amount := range []int64{0, -1, -1250} {
		svc, repo := newTxService()

		_, _, err := svc.Create(ctx, owner, "k1", model.Transaction{
			AccountID:  1,
			CategoryID: 1,
			Amount:     amount,
		})

		require.ErrorIs(t, err, apperr.ErrInvalidAmount)
		require.Empty(t, repo.created)
	}
}

func TestTransactionCreate_OwnershipOfAccountAndCategory(t *testing.T) {
	cases := []struct {
		name       string
		accountID  int64
		categoryID int64
		want       error
	}{
		{"foreign account", 2, 1, apperr.ErrAccountNotFound},
		{"missing account", 404, 1, apperr.ErrAccountNotFound},
		{"foreign category", 1, 3, apperr.ErrCategoryNotFound},
		{"missing category", 1, 404, apperr.ErrCategoryNotFound},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			svc, repo := newTxService()

			_, _, err := svc.Create(ctx, owner, "k1", model.Transaction{
				AccountID:  tc.accountID,
				CategoryID: tc.categoryID,
				Amount:     100,
			})

			require.ErrorIs(t, err, tc.want)
			require.Empty(t, repo.created)
		})
	}
}

func TestTransactionCreate_KindAndUserComeFromServer(t *testing.T) {
	svc, repo := newTxService()

	expense, _, err := svc.Create(ctx, owner, "k1", model.Transaction{
		AccountID:  1,
		CategoryID: 1,
		Amount:     100,
		UserID:     777,
		Kind:       categorymodel.CategoryKindIncome,
	},
	)
	require.NoError(t, err)

	income, _, err := svc.Create(ctx, owner, "k2", model.Transaction{
		AccountID:  1,
		CategoryID: 2,
		Amount:     100,
	})
	require.NoError(t, err)

	require.Equal(t, categorymodel.CategoryKindExpense, expense.Kind)
	require.Equal(t, categorymodel.CategoryKindIncome, income.Kind)
	require.Equal(t, owner, expense.UserID)
	require.Len(t, repo.created, 2)
}

func TestTransactionCreate_OccurredAt(t *testing.T) {
	svc, _ := newTxService()

	def, _, err := svc.Create(ctx, owner, "k1", model.Transaction{
		AccountID:  1,
		CategoryID: 1,
		Amount:     100,
	})
	require.NoError(t, err)
	require.WithinDuration(t, time.Now(), def.OccurredAt, 2*time.Second)
	require.Equal(t, "UTC", def.OccurredAt.Location().String())

	local := time.Date(2026, 12, 20, 15, 0, 0, 0, time.FixedZone("UTC+5", 5*3600))
	got, _, err := svc.Create(ctx, owner, "k2", model.Transaction{
		AccountID:  1,
		CategoryID: 1,
		Amount:     100,
		OccurredAt: local,
	})
	require.NoError(t, err)
	require.True(t, got.OccurredAt.Equal(local))
	require.Equal(t, "UTC", got.OccurredAt.Location().String())
}

func TestTransactionList_ClampsLimit(t *testing.T) {
	cases := map[int]int{
		0:    50,
		-5:   50,
		10:   10,
		1000: 200,
	}
	for in, want := range cases {
		svc, repo := newTxService()

		_, err := svc.List(ctx, owner, model.TransactionFilter{Limit: in})

		require.NoError(t, err)
		require.Equal(t, want, repo.lastFilter.Limit, "limit %d", in)
	}
}

func TestUpdate_AmountAndTime(t *testing.T) {
	repo := &fakeTxRepo{}
	s := NewTransactionService(repo, fakeAccounts{}, fakeCategories{}, nil)
	for _, amount := range []int64{0, -5} {
		_, err := s.Update(ctx, 1, 1, model.TransactionPatch{Amount: &amount}, false)
		require.ErrorIs(t, err, apperr.ErrInvalidAmount)
	}

	// Postgres округлил бы это время до 1 января, а событие осталось бы в декабре.
	at := time.Date(2026, 12, 31, 23, 59, 59, 999_999_900, time.UTC)
	_, err := s.Update(ctx, 1, 1, model.TransactionPatch{OccurredAt: &at}, false)
	require.NoError(t, err)
	require.Equal(t, at.Truncate(time.Microsecond), *repo.lastPatch.OccurredAt)
	require.Nil(t, repo.lastPatch.Amount)
}
