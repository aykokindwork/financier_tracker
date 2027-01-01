package httpx

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/aykokindwork/financier_tracker/internal/platform/app/apperr"
	"github.com/aykokindwork/financier_tracker/internal/platform/observability/metrics"
	"github.com/aykokindwork/financier_tracker/internal/platform/web/audit"
	"github.com/gin-gonic/gin"
	"github.com/prometheus/client_golang/prometheus/testutil"
	"github.com/stretchr/testify/require"
)

func TestErrorHandlerClientCanceled(t *testing.T) {
	gin.SetMode(gin.TestMode)
	canceled, cancel := context.WithCancel(context.Background())
	cancel()

	cases := []struct {
		name string
		ctx  context.Context
		err  error
		want int
	}{
		{"client gone", canceled, fmt.Errorf("insert: %w", context.Canceled), 499},
		{"canceled error, client alive", context.Background(), context.Canceled, 500},
		{"other error, client gone", canceled, io.ErrUnexpectedEOF, 500},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := gin.New()
			r.Use(ErrorHandler())
			r.GET("/", func(c *gin.Context) { _ = c.Error(tc.err) })

			rec := httptest.NewRecorder()
			req := httptest.NewRequest(http.MethodGet, "/", nil).WithContext(tc.ctx)
			r.ServeHTTP(rec, req)

			require.Equal(t, tc.want, rec.Code)
		})
	}
}

func TestErrorHandlerStatusByKind(t *testing.T) {
	gin.SetMode(gin.TestMode)
	for kind, want := range statusByKind {
		r := gin.New()
		r.Use(ErrorHandler())
		r.GET("/", func(c *gin.Context) { _ = c.Error(apperr.New(kind, "some_code", "msg")) })

		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))

		require.Equal(t, want, rec.Code)
		require.Contains(t, rec.Body.String(), "some_code")
	}
}

type fakeSink struct{ got []audit.Record }

func (f *fakeSink) Save(r audit.Record) {
	f.got = append(f.got, r)
}

func TestAuditMasksSecretsAndKeepsBody(t *testing.T) {
	gin.SetMode(gin.TestMode)
	sink := &fakeSink{}
	r := NewEngine(Audit(sink))
	var seen string
	r.POST("/x", func(c *gin.Context) {
		b, _ := io.ReadAll(c.Request.Body)
		seen = string(b)
		c.Status(http.StatusOK)
	})

	body := `{"user":{"password":"qwerty123"},"current_password":"qwerty123","New_Password":"qwerty123","refresh_token":"qwerty123","token":"qwerty123"}`
	req := httptest.NewRequest(http.MethodPost, "/x", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer abc.def")
	r.ServeHTTP(httptest.NewRecorder(), req)

	require.Equal(t, body, seen) // хендлер получил тело целиком
	require.Len(t, sink.got, 1)
	record := fmt.Sprintf("%+v", sink.got[0])
	require.NotContains(t, record, "qwerty123")
	require.NotContains(t, record, "abc.def")
}

func TestMetricsUseRouteTemplate(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := NewEngine(Metrics())
	r.GET("/x/:id", func(c *gin.Context) { c.Status(http.StatusOK) })
	counter := metrics.HTTPRequests.WithLabelValues("GET", "/x/:id", "200")
	before := testutil.ToFloat64(counter)

	for _, path := range []string{"/x/1", "/x/2"} {
		r.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, path, nil))
	}

	require.Equal(t, before+2, testutil.ToFloat64(counter))
}
