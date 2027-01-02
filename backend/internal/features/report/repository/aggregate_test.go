package repository

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"github.com/aykokindwork/financier_tracker/internal/features/report/model"
	"github.com/aykokindwork/financier_tracker/internal/platform/app/apperr"
)

// Настоящий драйвер и закрытый порт: проверяем не выдуманную ошибку, а ту, что приходит на деле.
func TestStorageDown(t *testing.T) {
	db, err := gorm.Open(postgres.Open("postgres://u:p@127.0.0.1:1/db?sslmode=disable"),
		&gorm.Config{DisableAutomaticPing: true, Logger: logger.Discard})
	require.NoError(t, err)
	err = NewAggregateRepository(db).Apply(context.Background(), 1, []model.TotalDelta{{}})
	require.ErrorIs(t, err, apperr.ErrStorageUnavailable)
}
