package httpx

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/aykokindwork/financier_tracker/internal/platform/apperr"
	"github.com/gin-gonic/gin"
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
