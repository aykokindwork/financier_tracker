package repository

import (
	"context"
	"time"

	"github.com/aykokindwork/financier_tracker/internal/platform/storage/storerr"
	"github.com/aykokindwork/financier_tracker/internal/platform/web/audit"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

type AuditRepository struct{ coll *mongo.Collection }

func NewAuditRepository(coll *mongo.Collection) *AuditRepository {
	return &AuditRepository{coll: coll}
}

func (r *AuditRepository) Save(ctx context.Context, rec audit.Record) error {
	_, err := r.coll.ReplaceOne(
		ctx,
		bson.M{"_id": rec.RequestID},
		rec,
		options.Replace().SetUpsert(true))
	return storerr.Mongo(err)
}

// Повторный вызов безопасен: существующие индексы не пересоздаются.
func (r *AuditRepository) EnsureIndexes(ctx context.Context, ttl time.Duration) error {
	_, err := r.coll.Indexes().CreateMany(ctx, []mongo.IndexModel{
		{
			Keys:    bson.D{{Key: "created_at", Value: 1}},
			Options: options.Index().SetExpireAfterSeconds(int32(ttl.Seconds())),
		},
		{Keys: bson.D{{Key: "user_id", Value: 1}, {Key: "created_at", Value: -1}}},
	})
	return err
}
