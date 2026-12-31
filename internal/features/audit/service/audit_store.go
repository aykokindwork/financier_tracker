package service

import (
	"context"
	"encoding/json"
	"time"

	"github.com/aykokindwork/financier_tracker/internal/platform/app/apperr"
	"github.com/aykokindwork/financier_tracker/internal/platform/brokers/kafkax"
	"github.com/aykokindwork/financier_tracker/internal/platform/web/audit"
)

// storeTimeout: сколько ждём базу за одну попытку, чтобы зависшая база не остановила обработчик молча.
const storeTimeout = 5 * time.Second

type AuditRepo interface {
	Save(ctx context.Context, rec audit.Record) error
}

type AuditStore struct{ repo AuditRepo }

func NewAuditStore(repo AuditRepo) *AuditStore {
	return &AuditStore{repo: repo}
}

func (s *AuditStore) Handle(ctx context.Context, m kafkax.Message) error {
	var rec audit.Record
	if err := json.Unmarshal(m.Value, &rec); err != nil || rec.RequestID == "" {
		return apperr.ErrEventInvalid // текст ошибки JSON не передаём: в нём бывают данные из тела
	}

	ctx, cancel := context.WithTimeout(ctx, storeTimeout)
	defer cancel()
	return s.repo.Save(ctx, rec)
}
