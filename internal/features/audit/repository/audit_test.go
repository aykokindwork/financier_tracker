package repository

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	"github.com/aykokindwork/financier_tracker/internal/platform/app/apperr"
	"github.com/aykokindwork/financier_tracker/internal/platform/web/audit"
)

// Настоящий драйвер и закрытый порт: проверяем не выдуманную ошибку, а ту, что приходит на деле.
func TestStorageDown(t *testing.T) {
	client, err := mongo.Connect(options.Client().ApplyURI("mongodb://127.0.0.1:1"))
	require.NoError(t, err)
	defer func() { _ = client.Disconnect(context.Background()) }()
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	err = NewAuditRepository(client.Database("x").Collection("x")).Save(ctx, audit.Record{RequestID: "r1"})
	require.ErrorIs(t, err, apperr.ErrStorageUnavailable)
}
