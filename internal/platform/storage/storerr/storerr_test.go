package storerr

import (
	"context"
	"errors"
	"fmt"
	"io"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/stretchr/testify/require"
	"go.mongodb.org/mongo-driver/v2/mongo"

	"github.com/aykokindwork/financier_tracker/internal/platform/app/apperr"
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
			got := Postgres(tt.err)
			require.ErrorIs(t, got, tt.want)
			require.ErrorIs(t, got, tt.err) // исходная ошибка не потерялась
		})
	}

	require.NoError(t, Postgres(nil))
	for _, err := range []error{unknown, pg("42P01"), context.Canceled} { // нет таблицы, остановка приложения
		require.Equal(t, err, Postgres(err))
	}
}

func TestMapMongoErr(t *testing.T) {
	require.NoError(t, Mongo(nil))
	require.ErrorIs(t, Mongo(context.DeadlineExceeded), apperr.ErrStorageUnavailable)
	require.ErrorIs(t, Mongo(mongo.CommandError{Code: 11600}), apperr.ErrStorageUnavailable)
	require.ErrorIs(t, Mongo(mongo.CommandError{Labels: []string{"NetworkError"}}), apperr.ErrStorageUnavailable)

	validation := mongo.CommandError{Code: 121}
	require.Equal(t, validation, Mongo(validation))
}
