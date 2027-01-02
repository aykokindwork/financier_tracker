package postgres

import (
	"bytes"
	"context"
	"io"
	"testing"

	"github.com/stretchr/testify/require"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

// Упавший запрос попадает в лог, а его значения нет. База не нужна: ошибку подставляем сами.
func TestLogger_HidesValues(t *testing.T) {
	var out bytes.Buffer
	db, err := gorm.Open(postgres.New(postgres.Config{Conn: brokenConn{}}),
		&gorm.Config{Logger: newLogger(&out), DisableAutomaticPing: true})
	require.NoError(t, err)

	err = db.WithContext(context.Background()).
		Exec("UPDATE transactions SET description = ? WHERE amount = ?", "Магазин Ромашка", 459000).Error
	require.ErrorIs(t, err, io.ErrUnexpectedEOF)
	require.Contains(t, out.String(), "UPDATE transactions SET description = $1")
	require.NotContains(t, out.String(), "Ромашка")
	require.NotContains(t, out.String(), "459000")
}
