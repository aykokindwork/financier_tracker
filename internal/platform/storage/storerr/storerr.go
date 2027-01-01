// Package storerr переводит ошибки хранилищ в ошибки приложения.
package storerr

import (
	"errors"
	"fmt"
	"io"
	"net"
	"strings"

	"github.com/jackc/pgx/v5/pgconn"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"gorm.io/gorm"

	"github.com/aykokindwork/financier_tracker/internal/platform/app/apperr"
)

// Postgres отвечает на вопрос «поможет ли время?»:
// ErrStorageUnavailable да, ErrStorageRejected нет. Непонятное возвращает как есть.
// Исходная ошибка остаётся внутри, для лога.
func Postgres(err error) error {
	var connectErr *pgconn.ConnectError
	if errors.As(err, &connectErr) { // не подключились, событие тут ни при чём
		return unavailable(err)
	}

	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && len(pgErr.Code) == 5 {
		switch pgErr.Code {
		case "57P01", "57P02", "57P03", // база останавливается или запускается
			"40001", "40P01": // конфликт транзакций, deadlock
			return unavailable(err)
		}

		switch pgErr.Code[:2] {
		case "08", "53": // нет связи, не хватает ресурсов
			return unavailable(err)
		case "22", "23": // плохие данные, нарушено ограничение
			return fmt.Errorf("%w: %w", apperr.ErrStorageRejected, err)
		}

		return err
	}

	if isNetworkErr(err) || pgconn.SafeToRetry(err) {
		return unavailable(err)
	}

	return err
}

func Mongo(err error) error {
	if mongo.IsTimeout(err) || mongo.IsNetworkError(err) || isNetworkErr(err) {
		return unavailable(err)
	}

	var srvErr mongo.ServerError
	if errors.As(err, &srvErr) {
		// База останавливается или сменился главный узел.
		for _, code := range []int{91, 189, 10107, 11600, 11602, 13435, 13436} {
			if srvErr.HasErrorCode(code) {
				return unavailable(err)
			}
		}
	}

	return err
}

// isNetworkErr: обрыв связи или таймаут. context.DeadlineExceeded тоже считается net.Error.
func isNetworkErr(err error) bool {
	var netErr net.Error
	return errors.As(err, &netErr) || errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF)
}

func unavailable(err error) error {
	return fmt.Errorf("%w: %w", apperr.ErrStorageUnavailable, err)
}

func Create(err error) error {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" {
		return apperr.ErrAlreadyExists
	}

	// Аккаунт удалили, пока шёл запрос.
	if pgErr != nil && pgErr.Code == "23503" && strings.HasSuffix(pgErr.ConstraintName, "_user_id_fkey") {
		return apperr.ErrUnauthorized
	}

	return err
}

func Find(err error) error {
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return apperr.ErrNotFound
	}

	return err
}
