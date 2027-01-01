package service

import (
	"context"

	"github.com/aykokindwork/financier_tracker/internal/features/transaction/model"
	"github.com/aykokindwork/financier_tracker/internal/platform/app/apperr"
)

// Duplicates возвращает до limit пар похожих операций, новые первыми. more: есть ещё.
func (s *TransactionService) Duplicates(ctx context.Context, userID int64, limit int) (out []model.Duplicate, more bool, err error) {
	ignored, err := s.repo.IgnoredPairs(ctx, userID)
	if err != nil {
		return nil, false, err
	}

	var pairs []model.Pair
	matcher := model.NewMatcher(ignored)
	err = s.repo.EachCandidate(ctx, userID, func(c model.Candidate) {
		if p, ok := matcher.Add(c); ok {
			pairs = append(pairs, p)
		}

		if len(pairs) >= 1000 { // все найденные пары в памяти не копим
			pairs = model.Newest(pairs, limit+1)
		}
	})
	if err != nil || len(pairs) == 0 {
		return nil, false, err
	}

	more = len(pairs) > limit
	pairs = model.Newest(pairs, limit)

	ids := make([]int64, 0, 2*len(pairs))
	for _, p := range pairs {
		ids = append(ids, p.First, p.Second)
	}

	found, err := s.repo.WithSource(ctx, userID, ids)
	if err != nil {
		return nil, false, err
	}

	for _, p := range pairs {
		first, ok1 := found[p.First]
		second, ok2 := found[p.Second]
		if ok1 && ok2 { // иначе операцию удалили, пока мы искали
			out = append(out, model.Duplicate{First: first, Second: second})
		}
	}

	return out, more, nil
}

// IgnoreDuplicate запоминает, что операции разные, и больше эту пару не предлагает.
func (s *TransactionService) IgnoreDuplicate(ctx context.Context, userID, a, b int64) error {
	if a == b {
		return apperr.ErrNotDuplicates
	}

	return s.repo.IgnorePair(ctx, userID, model.NewPairIDs(a, b))
}
