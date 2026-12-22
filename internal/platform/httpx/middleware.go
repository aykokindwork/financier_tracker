package httpx

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"strings"

	"github.com/aykokindwork/financier_tracker/internal/platform/apperr"
	"github.com/gin-gonic/gin"
	"github.com/go-playground/validator/v10"
)

const (
	userIDKey                 = "userID"
	statusClientClosedRequest = 499
)

type TokenParser interface {
	ParseToken(token string) (int64, error)
}

func Auth(p TokenParser) gin.HandlerFunc {
	return func(c *gin.Context) {
		token, ok := strings.CutPrefix(c.GetHeader("Authorization"), "Bearer ")
		if !ok || token == "" {
			_ = c.Error(apperr.ErrUnauthorized)
			c.Abort()
			return
		}
		uid, err := p.ParseToken(token)
		if err != nil {
			_ = c.Error(apperr.ErrUnauthorized)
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
	apperr.KindInvalid:         http.StatusBadRequest,
	apperr.KindUnauthorized:    http.StatusUnauthorized,
	apperr.KindForbidden:       http.StatusForbidden,
	apperr.KindNotFound:        http.StatusNotFound,
	apperr.KindConflict:        http.StatusConflict,
	apperr.KindPayloadTooLarge: http.StatusRequestEntityTooLarge,
}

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

		if abortIfClientGone(c, err) {
			return
		}

		slog.Error("internal error", "err", err, "method", c.Request.Method, "path", c.FullPath())
		c.JSON(http.StatusInternalServerError, gin.H{"error": gin.H{"code": "internal", "message": "internal error"}})
	}
}

func abortIfClientGone(c *gin.Context, err error) bool {
	if !errors.Is(c.Request.Context().Err(), context.Canceled) || !errors.Is(err, context.Canceled) {
		return false
	}
	slog.Debug("client canceled request", "path", c.FullPath())
	c.AbortWithStatus(statusClientClosedRequest)
	return true
}

func Invalid(c *gin.Context, err error) {
	msg := "invalid request body"
	var ve validator.ValidationErrors
	if errors.As(err, &ve) && len(ve) > 0 {
		f := ve[0]
		msg = strings.ToLower(f.Field()) + " is invalid (" + f.Tag() + ")"
	}
	_ = c.Error(apperr.New(apperr.KindInvalid, "invalid_request", msg))
}

type Validator interface {
	Validate() error
}

func BindJSON(c *gin.Context, req any) bool {
	return bind(c, req, c.ShouldBindJSON)
}

func BindQuery(c *gin.Context, req any) bool {
	return bind(c, req, c.ShouldBindQuery)
}

func bind(c *gin.Context, req any, fn func(any) error) bool {
	if err := fn(req); err != nil {
		Invalid(c, err)
		return false
	}
	if v, ok := req.(Validator); ok {
		if err := v.Validate(); err != nil {
			_ = c.Error(err)
			return false
		}
	}
	return true
}

func ParamID(c *gin.Context, name string) (int64, bool) {
	id, err := strconv.ParseInt(c.Param(name), 10, 64)
	if err != nil || id <= 0 {
		_ = c.Error(apperr.New(apperr.KindInvalid, "invalid_request", "invalid "+name))
		return 0, false
	}
	return id, true
}
