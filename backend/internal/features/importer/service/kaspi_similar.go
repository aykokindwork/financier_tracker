package service

import (
	"context"
	"time"

	transactionmodel "github.com/aykokindwork/financier_tracker/internal/features/transaction/model"
	"github.com/aykokindwork/financier_tracker/internal/platform/app/kaspifile"
)

// SimilarFinder отдаёт то, с чем сравнивать новые операции выписки.
type SimilarFinder interface {
	CandidatesNear(ctx context.Context, userID, accountID int64, from, to time.Time, amounts []int64) ([]transactionmodel.Candidate, error)
	IgnoredPairs(ctx context.Context, userID int64) ([]transactionmodel.PairIDs, error)
}

// saved говорит про каждую операцию выписки, сохранена ли она прошлым импортом.
func (s *KaspiImportService) saved(ctx context.Context, userID, accountID int64, ops []kaspifile.Operation) ([]bool, error) {
	out := make([]bool, len(ops))
	keys := kaspifile.Keys(accountID, ops)
	for start := 0; start < len(keys); start += s.batchSize {
		end := min(start+s.batchSize, len(keys))
		found, err := s.repo.HashesByKeys(ctx, userID, keys[start:end])
		if err != nil {
			return nil, err
		}

		for i := start; i < end; i++ {
			_, out[i] = found[keys[i]]
		}
	}

	return out, nil
}

// similar ищет новые операции, похожие на записанные раньше: номер в выписке -> номер операции в базе.
func (s *KaspiImportService) similar(
	ctx context.Context,
	userID, accountID int64,
	ops []kaspifile.Operation,
	saved []bool,
) (map[int]int64, error) {
	var added []transactionmodel.Candidate
	var amounts []int64
	var from, to time.Time
	for i, op := range ops {
		if saved[i] {
			continue
		}

		kind, amount := kindAndAmount(op.Amount)
		added = append(added, transactionmodel.Candidate{
			ID:     -int64(i) - 1,
			Day:    op.OccurredAt.Unix() / int64(24*time.Hour/time.Second),
			Like:   transactionmodel.Likeness{AccountID: accountID, Kind: kind, Amount: amount},
			Origin: transactionmodel.SourceKaspi,
		})
		amounts = append(amounts, amount)
		if from.IsZero() || op.OccurredAt.Before(from) {
			from = op.OccurredAt
		}

		if op.OccurredAt.After(to) {
			to = op.OccurredAt
		}
	}

	if len(added) == 0 {
		return nil, nil
	}

	// Сравниваем соседние дни. Ещё день нужен, чтобы увидеть пару самой соседней операции.
	candidates, err := s.repo.CandidatesNear(ctx, userID, accountID, from.AddDate(0, 0, -2), to.AddDate(0, 0, 3), amounts)
	if err != nil || len(candidates) == 0 {
		return nil, err
	}

	ignored, err := s.repo.IgnoredPairs(ctx, userID)
	if err != nil {
		return nil, err
	}

	out := map[int]int64{}
	for id, savedID := range transactionmodel.FindSimilar(candidates, added, ignored) {
		out[int(-id-1)] = savedID
	}

	return out, nil
}
