package repository

import (
	"context"
	"errors"
	"fmt"
	"io"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/stretchr/testify/require"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"github.com/aykokindwork/financier_tracker/internal/model"
	"github.com/aykokindwork/financier_tracker/internal/platform/app/apperr"
	"github.com/aykokindwork/financier_tracker/internal/platform/web/audit"
)

func TestMapPostgresErr(t *testing.T) {
	pg := func(code string) error { return fmt.Errorf("apply: %w", &pgconn.PgError{Code: code}) }
	unknown := errors.New("boom")
	tests := map[string]struct {
		err  error
		want error
	}{
		"connection lost":      {pg("08006"), apperr.ErrStorageUnavailable},
		"shutdown":             {pg("57P01"), apperr.ErrStorageUnavailable},
		"starting":             {pg("57P03"), apperr.ErrStorageUnavailable},
		"too many connections": {pg("53300"), apperr.ErrStorageUnavailable},
		"serialization":        {pg("40001"), apperr.ErrStorageUnavailable},
		"deadlock":             {pg("40P01"), apperr.ErrStorageUnavailable},
		"broken connection":    {fmt.Errorf("read: %w", io.ErrUnexpectedEOF), apperr.ErrStorageUnavailable},
		"timeout":              {context.DeadlineExceeded, apperr.ErrStorageUnavailable},
		"number out of range":  {pg("22003"), apperr.ErrStorageRejected},
		"constraint":           {pg("23503"), apperr.ErrStorageRejected},
		"our own error":        {apperr.ErrAccountNotFound, apperr.ErrAccountNotFound},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			got := mapPostgresErr(tt.err)
			require.ErrorIs(t, got, tt.want)
			require.ErrorIs(t, got, tt.err) // исходная ошибка не потерялась
		})
	}

	require.NoError(t, mapPostgresErr(nil))
	for _, err := range []error{unknown, pg("42P01"), context.Canceled} { // нет таблицы, остановка приложения
		require.Equal(t, err, mapPostgresErr(err))
	}
}

func TestMapMongoErr(t *testing.T) {
	require.NoError(t, mapMongoErr(nil))
	require.ErrorIs(t, mapMongoErr(context.DeadlineExceeded), apperr.ErrStorageUnavailable)
	require.ErrorIs(t, mapMongoErr(mongo.CommandError{Code: 11600}), apperr.ErrStorageUnavailable)
	require.ErrorIs(t, mapMongoErr(mongo.CommandError{Labels: []string{"NetworkError"}}), apperr.ErrStorageUnavailable)

	validation := mongo.CommandError{Code: 121}
	require.Equal(t, validation, mapMongoErr(validation))
}

// Настоящие драйверы и закрытый порт: проверяем не выдуманные ошибки, а те, что приходят на деле.
func TestStorageDown(t *testing.T) {
	t.Run("postgres", func(t *testing.T) {
		db, err := gorm.Open(postgres.Open("postgres://u:p@127.0.0.1:1/db?sslmode=disable"),
			&gorm.Config{DisableAutomaticPing: true, Logger: logger.Discard})
		require.NoError(t, err)
		err = NewAggregateRepository(db).Apply(context.Background(), 1, []model.TotalDelta{{}})
		require.ErrorIs(t, err, apperr.ErrStorageUnavailable)
	})

	t.Run("mongo", func(t *testing.T) {
		client, err := mongo.Connect(options.Client().ApplyURI("mongodb://127.0.0.1:1"))
		require.NoError(t, err)
		defer func() { _ = client.Disconnect(context.Background()) }()
		ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
		defer cancel()
		err = NewAuditRepository(client.Database("x").Collection("x")).Save(ctx, audit.Record{RequestID: "r1"})
		require.ErrorIs(t, err, apperr.ErrStorageUnavailable)
	})
}
