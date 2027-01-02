package repository

import (
	"context"

	"gorm.io/gorm"

	"github.com/aykokindwork/financier_tracker/internal/features/transaction/model"
	"github.com/aykokindwork/financier_tracker/internal/platform/app/apperr"
)

// Источник узнаём по ключу: его формат задают импорт CSV и импорт Kaspi. Остальное ввели руками.
const (
	originSQL = `CASE WHEN idempotency_key LIKE 'kaspi:%' THEN 'kaspi'
		WHEN idempotency_key LIKE 'import:%' THEN split_part(idempotency_key, '#', 1) ELSE 'manual' END`
	sourceSQL = `CASE WHEN idempotency_key LIKE 'kaspi:%' THEN 'kaspi'
		WHEN idempotency_key LIKE 'import:%' THEN 'csv' ELSE 'manual' END`
	candidateSQL = `SELECT id, (occurred_at AT TIME ZONE 'UTC')::date - DATE '1970-01-01', account_id, kind, amount, ` + originSQL + `
		FROM transactions WHERE user_id = ? AND deleted_at IS NULL`
)

// EachCandidate отдаёт операции в порядке, который нужен model.Matcher.
func (r *TransactionRepository) EachCandidate(ctx context.Context, userID int64, visit func(model.Candidate)) error {
	q := r.db.WithContext(ctx).Raw(candidateSQL+" ORDER BY account_id, kind, amount, occurred_at DESC, id DESC", userID)
	return candidates(q, visit)
}

func candidates(q *gorm.DB, visit func(model.Candidate)) error {
	rows, err := q.Rows()
	if err != nil {
		return err
	}
	defer rows.Close()

	for rows.Next() {
		var c model.Candidate
		if err := rows.Scan(&c.ID, &c.Day, &c.Like.AccountID, &c.Like.Kind, &c.Like.Amount, &c.Origin); err != nil {
			return err
		}

		visit(c)
	}

	return rows.Err()
}

func (r *TransactionRepository) IgnoredPairs(ctx context.Context, userID int64) ([]model.PairIDs, error) {
	var out []model.PairIDs
	err := r.db.WithContext(ctx).
		Raw(`SELECT first_id AS "first", second_id AS "second" FROM duplicate_ignores WHERE user_id = ?`, userID).
		Scan(&out).Error
	return out, err
}

func (r *TransactionRepository) WithSource(ctx context.Context, userID int64, ids []int64) (map[int64]model.SourcedTransaction, error) {
	var found []model.SourcedTransaction
	err := r.db.WithContext(ctx).Model(&model.Transaction{}).Select("*, "+sourceSQL+" AS source").
		Where("user_id = ? AND id IN ?", userID, ids).Scan(&found).Error
	out := make(map[int64]model.SourcedTransaction, len(found))
	for _, t := range found {
		out[t.ID] = t
	}

	return out, err
}

// IgnorePair запоминает, что операции разные. Повтор не ошибка.
func (r *TransactionRepository) IgnorePair(ctx context.Context, userID int64, p model.PairIDs) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := holdUser(tx, userID); err != nil {
			return err
		}

		var found []model.Candidate
		q := tx.Raw(candidateSQL+" AND id IN (?, ?)", userID, p.First, p.Second)
		if err := candidates(q, func(c model.Candidate) { found = append(found, c) }); err != nil {
			return err
		}

		if len(found) != 2 {
			return apperr.ErrNotFound
		}

		if !found[0].Similar(found[1]) {
			return apperr.ErrNotDuplicates
		}

		return tx.Exec("INSERT INTO duplicate_ignores (user_id, first_id, second_id) VALUES (?, ?, ?) ON CONFLICT DO NOTHING",
			userID, p.First, p.Second).Error
	})
}
