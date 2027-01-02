package model

import "time"

const (
	EventTransactionCreated = "transaction.created"
	EventTransactionUpdated = "transaction.updated"
	EventTransactionDeleted = "transaction.deleted"

	// EventTransactionCategory больше не отправляем, но старые события могут ждать в Kafka и DLQ.
	EventTransactionCategory = "transaction.category_changed"
)

// EventData это поля операции, от которых зависят суммы. Целиком составляет событие created и deleted.
type EventData struct {
	TransactionID int64     `json:"transaction_id"`
	UserID        int64     `json:"user_id"`
	AccountID     int64     `json:"account_id"`
	CategoryID    int64     `json:"category_id"`
	Kind          string    `json:"kind"`
	Amount        int64     `json:"amount"`
	OccurredAt    time.Time `json:"occurred_at"`
}

// TransactionUpdated: какой операция была и какой стала.
type TransactionUpdated struct {
	Old EventData `json:"old"`
	New EventData `json:"new"`
}

// TransactionCategoryChanged: CategoryID это новая категория, остальные поля операции не менялись.
type TransactionCategoryChanged struct {
	EventData
	OldCategoryID int64 `json:"old_category_id"`
}

// ChangeEvent выбирает событие после правки. Перевода для отчётов нет, поэтому операция,
// ставшая переводом, для них удалена, а переставшая им быть создана. Пустой eventType: сообщать нечего.
func ChangeEvent(old, updated Transaction) (eventType string, event any) {
	before, after := old.EventData(), updated.EventData()
	switch wasTransfer, isTransfer := old.TransferAccountID != nil, updated.TransferAccountID != nil; {
	case wasTransfer && isTransfer:
		return "", nil
	case isTransfer:
		return EventTransactionDeleted, before
	case wasTransfer:
		return EventTransactionCreated, after
	case before == after: // изменилось только описание
		return "", nil
	default:
		return EventTransactionUpdated, TransactionUpdated{Old: before, New: after}
	}
}

func (t Transaction) EventData() EventData {
	return EventData{
		TransactionID: t.ID,
		UserID:        t.UserID,
		AccountID:     t.AccountID,
		CategoryID:    t.CategoryID,
		Kind:          t.Kind,
		Amount:        t.Amount,
		OccurredAt:    t.OccurredAt.UTC(),
	}
}
