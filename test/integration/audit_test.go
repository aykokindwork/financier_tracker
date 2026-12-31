//go:build integration

package integration_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	auditrepository "github.com/aykokindwork/financier_tracker/internal/features/audit/repository"
	auditservice "github.com/aykokindwork/financier_tracker/internal/features/audit/service"
	"github.com/aykokindwork/financier_tracker/internal/platform/brokers/kafkax"
	"github.com/aykokindwork/financier_tracker/internal/platform/storage/mongox"
	"github.com/stretchr/testify/require"
	"go.mongodb.org/mongo-driver/v2/bson"
)

func TestAuditDB_UpsertByRequestID(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	client, err := mongox.Open("mongodb://localhost:27017")
	require.NoError(t, err)
	coll := client.Database("finance_test").Collection(fmt.Sprintf("audit_%d", time.Now().UnixNano()))
	t.Cleanup(func() {
		_ = coll.Drop(context.Background())
		_ = client.Disconnect(context.Background())
	})

	store := auditservice.NewAuditStore(auditrepository.NewAuditRepository(coll))
	msg := kafkax.Message{Value: []byte(`{"request_id":"r1","status":201}`)}
	require.NoError(t, store.Handle(ctx, msg))
	require.NoError(t, store.Handle(ctx, msg)) // повторная доставка

	n, err := coll.CountDocuments(ctx, bson.M{})
	require.NoError(t, err)
	require.EqualValues(t, 1, n)
}

func TestAuditDB_Indexes(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	client, err := mongox.Open("mongodb://localhost:27017")
	require.NoError(t, err)
	coll := client.Database("finance_test").Collection(fmt.Sprintf("audit_%d", time.Now().UnixNano()))
	t.Cleanup(func() {
		_ = coll.Drop(context.Background())
		_ = client.Disconnect(context.Background())
	})

	repo := auditrepository.NewAuditRepository(coll)
	require.NoError(t, repo.EnsureIndexes(ctx, time.Hour))
	require.NoError(t, repo.EnsureIndexes(ctx, time.Hour)) // перезапуск приложения

	specs, err := coll.Indexes().ListSpecifications(ctx)
	require.NoError(t, err)
	var ttl int32
	for _, s := range specs {
		if s.Name == "created_at_1" && s.ExpireAfterSeconds != nil {
			ttl = *s.ExpireAfterSeconds
		}
	}

	require.EqualValues(t, 3600, ttl)
}
