package delivery

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"

	"github.com/aykokindwork/financier_tracker/internal/features/transaction/model"
	"github.com/aykokindwork/financier_tracker/internal/platform/web/httpx"
)

// bigExport пишет 50 МБ: столько не помещается в буферы сети.
type bigExport struct{ TransactionService }

func (bigExport) Export(_ context.Context, _ int64, _ model.Period, dst io.Writer) error {
	_, err := io.CopyN(dst, strings.NewReader(strings.Repeat("x", 50<<20)), 50<<20)
	return err
}

func exportServer(t *testing.T, limit time.Duration) (*httptest.Server, *TransactionHandler) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	h := &TransactionHandler{svc: bigExport{}, exports: newExportSlots(5, 0), exportSendLimit: limit}
	r := httpx.NewEngine()
	r.GET("/export", h.Export)
	r.GET("/ping", func(c *gin.Context) { c.Status(http.StatusNoContent) })
	srv := httptest.NewServer(r)
	t.Cleanup(srv.Close)
	return srv, h
}

func (s *exportSlots) used() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.users)
}

// Клиент замер и не закрывает соединение: через срок сервер обрывает его сам и освобождает место.
func TestExport_StalledDownloadIsCut(t *testing.T) {
	srv, h := exportServer(t, time.Second)
	r, err := http.Get(srv.URL + "/export")
	require.NoError(t, err)
	defer r.Body.Close()
	require.Equal(t, 1, h.exports.used())
	require.Eventually(t, func() bool { return h.exports.used() == 0 }, 5*time.Second, 20*time.Millisecond)

	n, err := io.Copy(io.Discard, r.Body)
	require.ErrorIs(t, err, io.ErrUnexpectedEOF) // браузер покажет ошибку, а не целый файл
	require.Less(t, n, int64(50<<20))
}

// Срок относится к одной выгрузке. Следующие запросы по тому же соединению он не трогает.
func TestExport_DeadlineIsForOneRequest(t *testing.T) {
	srv, _ := exportServer(t, time.Second)
	r, err := http.Get(srv.URL + "/export")
	require.NoError(t, err)
	n, err := io.Copy(io.Discard, r.Body)
	require.NoError(t, err)
	require.NoError(t, r.Body.Close())
	require.EqualValues(t, 50<<20, n)

	time.Sleep(1100 * time.Millisecond)
	req, err := http.NewRequest(http.MethodPost, srv.URL+"/ping", nil) // POST клиент сам не повторяет
	require.NoError(t, err)
	r, err = http.DefaultClient.Do(req)
	require.NoError(t, err)
	require.NoError(t, r.Body.Close())
	require.Equal(t, http.StatusNotFound, r.StatusCode)
}
