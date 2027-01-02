package httpx

import (
	"bytes"
	"context"
	"crypto/rand"
	"errors"
	"io"
	"log/slog"
	"math"
	"net/http"
	"reflect"
	"strconv"
	"strings"
	"time"

	"github.com/aykokindwork/financier_tracker/internal/platform/app/apperr"
	"github.com/aykokindwork/financier_tracker/internal/platform/observability/metrics"
	"github.com/aykokindwork/financier_tracker/internal/platform/web/audit"
	"github.com/gin-gonic/gin"
	"github.com/gin-gonic/gin/binding"
	"github.com/go-playground/validator/v10"
)

const (
	userIDKey                 = "userID"
	sessionIDKey              = "sessionID"
	statusClientClosedRequest = 499
)

type Authenticator interface {
	Authenticate(ctx context.Context, token string) (userID int64, sessionID string, err error)
}

func Auth(a Authenticator) gin.HandlerFunc {
	return func(c *gin.Context) {
		token, ok := strings.CutPrefix(c.GetHeader("Authorization"), "Bearer ")
		if !ok || token == "" {
			_ = c.Error(apperr.ErrUnauthorized)
			c.Abort()
			return
		}

		uid, sid, err := a.Authenticate(c.Request.Context(), token)
		if err != nil {
			_ = c.Error(err)
			c.Abort()
			return
		}

		c.Set(userIDKey, uid)
		c.Set(sessionIDKey, sid)
		c.Next()
	}
}

func UserID(c *gin.Context) int64 {
	return c.GetInt64(userIDKey)
}

// SessionID это номер текущего входа, есть только после Auth.
func SessionID(c *gin.Context) string {
	return c.GetString(sessionIDKey)
}

// errors
var statusByKind = map[apperr.Kind]int{
	apperr.KindInvalid:         http.StatusBadRequest,
	apperr.KindUnauthorized:    http.StatusUnauthorized,
	apperr.KindForbidden:       http.StatusForbidden,
	apperr.KindNotFound:        http.StatusNotFound,
	apperr.KindConflict:        http.StatusConflict,
	apperr.KindPayloadTooLarge: http.StatusRequestEntityTooLarge,
	apperr.KindUnavailable:     http.StatusServiceUnavailable,
	apperr.KindTooManyRequests: http.StatusTooManyRequests,
}

// ErrorResponse это тело любой ошибки.
type ErrorResponse struct {
	Error ErrorBody `json:"error"`
}

// ErrorBody: по code решает программа, message это пояснение для разработчика.
type ErrorBody struct {
	Code    string `json:"code"`
	Message string `json:"message"`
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
				var later *apperr.RetryLater
				if errors.As(err, &later) {
					c.Header("Retry-After", strconv.Itoa(int(math.Ceil(later.After.Seconds()))))
				}

				c.JSON(status, ErrorResponse{ErrorBody{Code: ae.Code, Message: ae.Message}})
				return
			}
		}

		if abortIfClientGone(c, err) {
			return
		}

		slog.ErrorContext(c.Request.Context(), "request failed", "err", err.Error())
		c.JSON(http.StatusInternalServerError, ErrorResponse{ErrorBody{Code: "internal", Message: "internal error"}})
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

// Валидатор называет поля так же, как клиент: from_account_id, а не FromAccountID.
func init() {
	if v, ok := binding.Validator.Engine().(*validator.Validate); ok {
		v.RegisterTagNameFunc(fieldName)
	}
}

func fieldName(f reflect.StructField) string {
	for _, tag := range []string{"json", "form"} {
		if name, _, _ := strings.Cut(f.Tag.Get(tag), ","); name != "" && name != "-" {
			return name
		}
	}

	return f.Name
}

func Invalid(c *gin.Context, err error) {
	msg := "invalid request body"
	var ve validator.ValidationErrors
	if errors.As(err, &ve) && len(ve) > 0 {
		f := ve[0]
		msg = f.Field() + " is invalid (" + f.Tag() + ")"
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

const maxAuditBody = 4 << 10

func Audit(sink audit.Sink) gin.HandlerFunc {
	return func(c *gin.Context) {
		if c.Request.URL.Path == "/healthz" {
			return
		}

		start := time.Now()
		id := rand.Text()
		c.Header("X-Request-ID", id)
		body := captureBody(c)

		c.Next() // здесь работает сам запрос

		sink.Save(audit.Record{
			RequestID: id, CreatedAt: start.UTC(), UserID: UserID(c),
			Method: c.Request.Method, Path: c.Request.URL.Path,
			Query: audit.Query(c.Request.URL.Query()), Status: c.Writer.Status(),
			DurationMS: time.Since(start).Milliseconds(),
			Headers:    audit.Headers(c.Request.Header), Body: body,
		})
	}
}

// читает тело и кладёт обратно, чтобы хендлер тоже смог его прочитать
func captureBody(c *gin.Context) string {
	r := c.Request
	if r.ContentLength == 0 {
		return ""
	}

	if r.ContentLength < 0 || r.ContentLength > maxAuditBody {
		return "[not logged]"
	}

	raw, err := io.ReadAll(r.Body)
	r.Body = io.NopCloser(bytes.NewReader(raw))
	if err != nil {
		return "[not logged]"
	}

	return audit.Body(c.ContentType(), raw)
}

func Metrics() gin.HandlerFunc {
	return func(c *gin.Context) {
		start := time.Now()
		c.Next()
		route := c.FullPath()
		if route == "" {
			route = "unknown" // 404: чужие пути не плодят ряды
		}

		metrics.HTTPRequests.WithLabelValues(c.Request.Method, route, strconv.Itoa(c.Writer.Status())).Inc()
		metrics.HTTPDuration.WithLabelValues(c.Request.Method, route).Observe(time.Since(start).Seconds())
	}
}
