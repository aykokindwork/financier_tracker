package service

import (
	"context"
	"encoding/json"
	"log/slog"
	"time"

	"github.com/aykokindwork/financier_tracker/internal/platform/brokers/kafkax"
	"github.com/aykokindwork/financier_tracker/internal/platform/web/audit"
)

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
		slog.Warn("skip bad audit message", "err", err)
		return nil
	}

	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	return s.repo.Save(ctx, rec) // ошибка: consumer повторит
}
