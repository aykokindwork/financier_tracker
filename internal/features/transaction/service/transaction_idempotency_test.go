package service

import (
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/aykokindwork/financier_tracker/internal/features/transaction/model"
	"github.com/aykokindwork/financier_tracker/internal/platform/app/apperr"
)

func baseTx() model.Transaction {
	return model.Transaction{
		AccountID:   1,
		CategoryID:  1,
		Amount:      1250,
		Description: "milk",
		OccurredAt:  time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC),
	}
}

func TestRequestHash(t *testing.T) {
	base := baseTx()
	h := model.RequestHash(base)

	require.Equal(t, h, model.RequestHash(base), "хеш детерминирован")

	sameInstant := base
	sameInstant.OccurredAt = base.OccurredAt.In(time.FixedZone("UTC+5", 5*3600))
	require.Equal(t, h, model.RequestHash(sameInstant), "тот же момент в другом поясе даёт тот же хеш")

	mutations := map[string]func(*model.Transaction){
		"account":        func(x *model.Transaction) { x.AccountID = 2 },
		"category":       func(x *model.Transaction) { x.CategoryID = 2 },
		"amount":         func(x *model.Transaction) { x.Amount = 1251 },
		"description":    func(x *model.Transaction) { x.Description = "bread" },
		"occurred_at":    func(x *model.Transaction) { x.OccurredAt = x.OccurredAt.Add(time.Second) },
		"no occurred_at": func(x *model.Transaction) { x.OccurredAt = time.Time{} },
	}
	for name, mutate := range mutations {
		t.Run(name, func(t *testing.T) {
			x := base
			mutate(&x)
			require.NotEqual(t, h, model.RequestHash(x))
		})
	}
}

func TestTransactionCreate_KeyValidation(t *testing.T) {
	cases := []struct {
		name string
		key  string
		want error
	}{
		{"empty", "", apperr.ErrIdempotencyKeyRequired},
		{"blank", "   ", apperr.ErrIdempotencyKeyRequired},
		{"too long", strings.Repeat("k", 256), apperr.ErrIdempotencyKeyInvalid},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			svc, repo := newTxService()

			_, _, err := svc.Create(ctx, owner, tc.key, baseTx())

			require.ErrorIs(t, err, tc.want)
			require.Empty(t, repo.created)
		})
	}

	svc, _ := newTxService()
	_, _, err := svc.Create(ctx, owner, strings.Repeat("k", 255), baseTx())
	require.NoError(t, err, "ключ длиной ровно 255 допустим")
}

func TestTransactionCreate_Replay(t *testing.T) {
	svc, repo := newTxService()

	first, replayed, err := svc.Create(ctx, owner, "k1", baseTx())
	require.NoError(t, err)
	require.False(t, replayed)

	second, replayed, err := svc.Create(ctx, owner, "k1", baseTx())
	require.NoError(t, err)
	require.True(t, replayed)
	require.Equal(t, first.ID, second.ID)
	require.Len(t, repo.created, 1, "дубль не создан")
}

func TestTransactionCreate_SameKeyDifferentBody(t *testing.T) {
	svc, repo := newTxService()
	_, _, err := svc.Create(ctx, owner, "k1", baseTx())
	require.NoError(t, err)

	other := baseTx()
	other.Amount = 9999
	_, _, err = svc.Create(ctx, owner, "k1", other)

	require.ErrorIs(t, err, apperr.ErrIdempotencyKeyReused)
	require.Len(t, repo.created, 1)
}

// Без occurred_at сервис подставляет now(). Хеш считается ДО подстановки,
// поэтому повтор такого же запроса не должен превращаться в «другое тело».
func TestTransactionCreate_ReplayWithoutOccurredAt(t *testing.T) {
	svc, repo := newTxService()
	in := baseTx()
	in.OccurredAt = time.Time{}

	first, _, err := svc.Create(ctx, owner, "k1", in)
	require.NoError(t, err)
	second, replayed, err := svc.Create(ctx, owner, "k1", in)

	require.NoError(t, err)
	require.True(t, replayed)
	require.True(t, first.OccurredAt.Equal(second.OccurredAt), "отдаётся исходное время, не новое now()")
	require.Len(t, repo.created, 1)
}

// Неудачная попытка (например, чужой счёт) не должна «сжигать» ключ.
func TestTransactionCreate_FailedAttemptDoesNotConsumeKey(t *testing.T) {
	svc, repo := newTxService()

	bad := baseTx()
	bad.AccountID = 2 // чужой счёт
	_, _, err := svc.Create(ctx, owner, "k1", bad)
	require.ErrorIs(t, err, apperr.ErrAccountNotFound)
	require.Empty(t, repo.created)

	_, replayed, err := svc.Create(ctx, owner, "k1", baseTx())
	require.NoError(t, err)
	require.False(t, replayed)
	require.Len(t, repo.created, 1)
}
