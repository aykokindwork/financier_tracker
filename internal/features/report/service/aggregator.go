package service

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"time"

	"github.com/aykokindwork/financier_tracker/internal/features/report/model"
	transactionmodel "github.com/aykokindwork/financier_tracker/internal/features/transaction/model"
	"github.com/aykokindwork/financier_tracker/internal/platform/app/apperr"
	"github.com/aykokindwork/financier_tracker/internal/platform/brokers/kafkax"
)

// storeTimeout: сколько ждём базу за одну попытку. Без него зависшая база
// остановила бы обработчик молча, без повторов и записей в логе.
const storeTimeout = 5 * time.Second

type AggregateRepo interface {
	Apply(ctx context.Context, eventID int64, deltas []model.TotalDelta) error
}

type Aggregator struct{ repo AggregateRepo }

func NewAggregator(repo AggregateRepo) *Aggregator {
	return &Aggregator{repo: repo}
}

func (a *Aggregator) Handle(ctx context.Context, m kafkax.Message) error {
	id, err := strconv.ParseInt(m.Headers["event_id"], 10, 64)
	if err != nil {
		return fmt.Errorf("%w: event_id header", apperr.ErrEventInvalid)
	}

	deltas, err := totalDeltas(m.Headers["event_type"], m.Value)
	if err != nil {
		return fmt.Errorf("event %d: %w", id, err)
	}

	ctx, cancel := context.WithTimeout(ctx, storeTimeout)
	defer cancel()
	return a.repo.Apply(ctx, id, deltas)
}

// totalDeltas переводит событие в поправки к месячным суммам.
// Текст ошибки JSON не передаём: в нём бывают значения из тела, например сумма.
func totalDeltas(eventType string, payload []byte) ([]model.TotalDelta, error) {
	switch eventType {
	case transactionmodel.EventTransactionCreated:
		var ev transactionmodel.TransactionCreated
		if json.Unmarshal(payload, &ev) != nil {
			return nil, apperr.ErrEventInvalid
		}

		return []model.TotalDelta{newDelta(ev, ev.CategoryID, 1)}, nil
	case transactionmodel.EventTransactionCategory:
		var ev transactionmodel.TransactionCategoryChanged
		if json.Unmarshal(payload, &ev) != nil {
			return nil, apperr.ErrEventInvalid
		}

		// Из старой категории вычитаем, к новой прибавляем.
		return []model.TotalDelta{
			newDelta(ev.TransactionCreated, ev.OldCategoryID, -1),
			newDelta(ev.TransactionCreated, ev.CategoryID, 1),
		}, nil
	default:
		return nil, fmt.Errorf("%w: %q", apperr.ErrEventUnknownType, eventType)
	}
}

// newDelta: sign 1 добавляет операцию в категорию, -1 убирает.
func newDelta(ev transactionmodel.TransactionCreated, categoryID, sign int64) model.TotalDelta {
	return model.TotalDelta{
		UserID:     ev.UserID,
		AccountID:  ev.AccountID,
		CategoryID: categoryID,
		OccurredAt: ev.OccurredAt,
		Amount:     sign * ev.Amount,
		Count:      sign,
	}
}
