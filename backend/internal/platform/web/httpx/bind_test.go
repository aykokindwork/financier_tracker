package httpx

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

// В ошибке поле называется так, как его прислал клиент.
func TestBind_FieldNameInError(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(ErrorHandler())
	r.POST("/", func(c *gin.Context) {
		var req struct {
			FromAccountID int64 `json:"from_account_id" binding:"required"`
		}
		BindJSON(c, &req)
	})
	r.GET("/", func(c *gin.Context) {
		var q struct {
			AccountID int64 `form:"account_id" binding:"required"`
		}
		BindQuery(c, &q)
	})

	for method, want := range map[string]string{
		http.MethodPost: "from_account_id is invalid (required)",
		http.MethodGet:  "account_id is invalid (required)",
	} {
		t.Run(method, func(t *testing.T) {
			w := httptest.NewRecorder()
			r.ServeHTTP(w, httptest.NewRequest(method, "/", strings.NewReader("{}")))
			require.Equal(t, http.StatusBadRequest, w.Code)
			require.JSONEq(t, `{"error":{"code":"invalid_request","message":"`+want+`"}}`, w.Body.String())
		})
	}
}
