package delivery

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"

	"github.com/aykokindwork/financier_tracker/internal/features/transaction/model"
	"github.com/aykokindwork/financier_tracker/internal/platform/storage/filestore"
	"github.com/aykokindwork/financier_tracker/internal/platform/web/httpx"
)

type csvService struct{ TransactionService }

func (csvService) Export(context.Context, int64, model.ExportQuery) (func(io.Writer) error, error) {
	return func(dst io.Writer) error {
		_, err := io.WriteString(dst, "a;b")
		return err
	}, nil
}

// linkStore ведёт себя как внешнее хранилище: файл у себя, клиенту ссылка.
type linkStore struct {
	saved  strings.Builder
	closed bool
}

func (s *linkStore) Save(_ context.Context, _ int64, write func(io.Writer) error) (filestore.File, error) {
	return s, write(&s.saved)
}

func (s *linkStore) Send(w http.ResponseWriter, r *http.Request, name, _ string) error {
	http.Redirect(w, r, "https://files.example.com/"+name+"?signature=x", http.StatusSeeOther)
	return nil
}

func (s *linkStore) Close() error {
	s.closed = true
	return nil
}

// Обработчик не зависит от того, где лежит файл.
func TestExport_ExternalStore(t *testing.T) {
	gin.SetMode(gin.TestMode)
	store := &linkStore{}
	r := httpx.NewEngine()
	Register(r, csvService{}, store)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/transactions/export", nil))
	require.Equal(t, http.StatusSeeOther, w.Code)
	require.Equal(t, "https://files.example.com/transactions.csv?signature=x", w.Header().Get("Location"))
	require.Equal(t, "a;b", store.saved.String())
	require.True(t, store.closed)
}
