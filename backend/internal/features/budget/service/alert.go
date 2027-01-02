package service

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"time"

	"github.com/aykokindwork/financier_tracker/internal/features/budget/model"
	categorymodel "github.com/aykokindwork/financier_tracker/internal/features/category/model"
	transactionmodel "github.com/aykokindwork/financier_tracker/internal/features/transaction/model"
	"github.com/aykokindwork/financier_tracker/internal/platform/app/apperr"
	"github.com/aykokindwork/financier_tracker/internal/platform/brokers/kafkax"
)

// storeTimeout: сколько ждём базу за одну попытку. Иначе зависшая база остановила бы обработчик молча.
const storeTimeout = 5 * time.Second

type AlertRepo interface {
	AlertIfExceeded(ctx context.Context, userID, categoryID int64, month time.Time) (created bool, err error)
	ListByUserID(ctx context.Context, userID int64) ([]model.Alert, error)
}

// AlertService узнаёт об операциях из Kafka и предупреждает о превышении лимита.
// Суммы из событий не складывает, а считает расходы заново по операциям. Поэтому повтор события
// и чужой порядок ему не мешают.
type AlertService struct {
	repo AlertRepo
	now  func() time.Time
}

func NewAlertService(repo AlertRepo) *AlertService {
	return &AlertService{repo: repo, now: time.Now}
}

func (s *AlertService) List(ctx context.Context, userID int64) ([]model.Alert, error) {
	return s.repo.ListByUserID(ctx, userID)
}

func (s *AlertService) Handle(ctx context.Context, m kafkax.Message) error {
	ev, grew, err := spending(m.Headers["event_type"], m.Value)
	if err != nil {
		return err
	}

	// Только текущий месяц: старая выписка или чтение топика с начала не должны будить прошлогодние лимиты.
	month := model.MonthOf(ev.OccurredAt)
	if !grew || ev.Kind != categorymodel.CategoryKindExpense || !month.Equal(model.MonthOf(s.now())) {
		return nil
	}

	ctx, cancel := context.WithTimeout(ctx, storeTimeout)
	defer cancel()
	created, err := s.repo.AlertIfExceeded(ctx, ev.UserID, ev.CategoryID, month)
	if created {
		slog.InfoContext(ctx, "budget exceeded", "user_id", ev.UserID, "category_id", ev.CategoryID)
	}

	return err
}

// spending возвращает операцию, из-за которой расходы могли вырасти. false: вырасти они не могли.
// Текст ошибки JSON не передаём: в нём бывают значения из тела, например сумма.
func spending(eventType string, payload []byte) (ev transactionmodel.EventData, grew bool, err error) {
	switch eventType {
	case transactionmodel.EventTransactionDeleted:
		return ev, false, nil
	case transactionmodel.EventTransactionCreated, transactionmodel.EventTransactionCategory: // у обоих category_id новый
		err = json.Unmarshal(payload, &ev)
	case transactionmodel.EventTransactionUpdated:
		var updated transactionmodel.TransactionUpdated
		err = json.Unmarshal(payload, &updated)
		ev = updated.New
	default:
		return ev, false, fmt.Errorf("%w: %q", apperr.ErrEventUnknownType, eventType)
	}

	if err != nil {
		return ev, false, apperr.ErrEventInvalid
	}

	return ev, true, nil
}
