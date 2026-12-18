package httpx

import (
	"errors"
	"log/slog"
	"net/http"
	"strings"

	"github.com/aykokindwork/financier_tracker/internal/apperr"
	"github.com/gin-gonic/gin"
)

const userIDKey = "userID"

var errUnauthorized = apperr.New(apperr.KindUnauthorized, "unauthorized", "unauthorized")

type TokenParser interface {
	ParseToken(token string) (int64, error)
}

func Auth(p TokenParser) gin.HandlerFunc {
	return func(c *gin.Context) {
		token, ok := strings.CutPrefix(c.GetHeader("Authorization"), "Bearer ")
		if !ok || token == "" {
			_ = c.Error(errUnauthorized)
			c.Abort()
			return
		}
		uid, err := p.ParseToken(token)
		if err != nil {
			_ = c.Error(errUnauthorized)
			c.Abort()
			return
		}
		c.Set(userIDKey, uid)
		c.Next()
	}
}

func UserID(c *gin.Context) int64 { return c.GetInt64(userIDKey) }

// errors
var statusByKind = map[apperr.Kind]int{
	apperr.KindInvalid:      http.StatusBadRequest,
	apperr.KindUnauthorized: http.StatusUnauthorized,
	apperr.KindForbidden:    http.StatusForbidden,
	apperr.KindNotFound:     http.StatusNotFound,
	apperr.KindConflict:     http.StatusConflict,
}

// ErrorHandler должен быть зарегистрирован до роутов.
func ErrorHandler() gin.HandlerFunc {
	return func(c *gin.Context) {
		c.Next()
		if len(c.Errors) == 0 || c.Writer.Written() {
			return
		}
		err := c.Errors.Last().Err

		var ae *apperr.Error
		if errors.As(err, &ae) {
			if status, ok := statusByKind[ae.Kind]; ok {
				c.JSON(status, gin.H{"error": gin.H{"code": ae.Code, "message": ae.Message}})
				return
			}
		}
		slog.Error("internal error", "err", err, "method", c.Request.Method, "path", c.FullPath())
		c.JSON(http.StatusInternalServerError, gin.H{"error": gin.H{"code": "internal", "message": "internal error"}})
	}
}

// Invalid: ошибка биндинга/валидации запроса -> 400.
func Invalid(c *gin.Context, err error) {
	_ = c.Error(apperr.New(apperr.KindInvalid, "invalid_request", err.Error()))
}
