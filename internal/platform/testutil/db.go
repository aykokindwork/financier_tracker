package testutil

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/pressly/goose/v3"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/aykokindwork/financier_tracker/internal/platform/storage/postgres"
)

// OpenTestDB подключается к TEST_DB_DSN, накатывает миграции и очищает таблицы.
// Без TEST_DB_DSN тест пропускается. Работает только с БД, имя которой заканчивается на _test.
func OpenTestDB(t *testing.T) (*gorm.DB, *sql.DB) {
	t.Helper()
	dsn := os.Getenv("TEST_DB_DSN")
	if dsn == "" {
		t.Skip("TEST_DB_DSN is not set")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	gdb, sqlDB, err := postgres.Open(ctx, dsn)
	require.NoError(t, err)
	t.Cleanup(func() { _ = sqlDB.Close() })

	var name string
	require.NoError(t, gdb.Raw("SELECT current_database()").Scan(&name).Error)
	require.True(t, strings.HasSuffix(name, "_test"),
		"refusing to run on database %q: name must end with _test", name)

	require.NoError(t, goose.SetDialect("postgres"))
	require.NoError(t, goose.Up(sqlDB, migrationsDir()))

	require.NoError(t, gdb.Exec(
		"TRUNCATE transactions, outbox_events, processed_events, monthly_totals, category_rules, categories, accounts, users RESTART IDENTITY CASCADE").Error)
	return gdb, sqlDB
}

func migrationsDir() string {
	_, file, _, _ := runtime.Caller(0)
	return filepath.Join(filepath.Dir(file), "..", "..", "..", "migrations")
}
