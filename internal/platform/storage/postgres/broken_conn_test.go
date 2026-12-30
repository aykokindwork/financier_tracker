package postgres

import (
	"context"
	"database/sql"
	"io"
)

// brokenConn это соединение, где падает любой запрос.
type brokenConn struct{}

func (brokenConn) PrepareContext(context.Context, string) (*sql.Stmt, error) {
	return nil, io.ErrUnexpectedEOF
}

func (brokenConn) ExecContext(context.Context, string, ...any) (sql.Result, error) {
	return nil, io.ErrUnexpectedEOF
}

func (brokenConn) QueryContext(context.Context, string, ...any) (*sql.Rows, error) {
	return nil, io.ErrUnexpectedEOF
}

func (brokenConn) QueryRowContext(context.Context, string, ...any) *sql.Row { return nil }
