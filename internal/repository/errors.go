package repository

import (
	"errors"

	"github.com/aykokindwork/financier_tracker/internal/platform/app/apperr"
	"github.com/jackc/pgx/v5/pgconn"
	"gorm.io/gorm"
)

func mapCreateErr(err error) error {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" {
		return apperr.ErrAlreadyExists
	}

	return err
}

func mapFindErr(err error) error {
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return apperr.ErrNotFound
	}

	return err
}
