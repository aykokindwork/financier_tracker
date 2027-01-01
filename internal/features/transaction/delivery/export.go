package delivery

import (
	"fmt"
	"io"
	"net/http"
	"os"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/aykokindwork/financier_tracker/internal/features/transaction/schema"
	"github.com/aykokindwork/financier_tracker/internal/platform/web/httpx"
)

// Export сначала пишет весь файл на диск и только потом отдаёт. Поэтому медленное скачивание
// не держит соединение с базой, а ошибка базы не превращается в обрезанный файл.
func (h *TransactionHandler) Export(c *gin.Context) {
	var q schema.ExportQuery
	if !httpx.BindQuery(c, &q) {
		return
	}

	release, err := h.exports.take(c.Request.Context(), httpx.UserID(c))
	if err != nil {
		_ = c.Error(err)
		return
	}
	defer release()

	f, err := tempFile()
	if err != nil {
		_ = c.Error(err)
		return
	}
	defer f.Close()

	if err := h.svc.Export(c.Request.Context(), httpx.UserID(c), q.Period, f); err != nil {
		_ = c.Error(err)
		return
	}

	size, err := f.Seek(0, io.SeekCurrent)
	if err == nil {
		_, err = f.Seek(0, io.SeekStart)
	}

	if err != nil {
		_ = c.Error(fmt.Errorf("export file: %w", err))
		return
	}

	// Зависшее скачивание держало бы файл вечно. Следующих запросов срок не касается: Go снимает его сам.
	deadline := time.Now().Add(h.exportSendLimit)
	if err := http.NewResponseController(c.Writer).SetWriteDeadline(deadline); err != nil {
		_ = c.Error(fmt.Errorf("export deadline: %w", err))
		return
	}

	c.DataFromReader(http.StatusOK, size, "text/csv; charset=utf-8", f, map[string]string{
		"Content-Disposition": `attachment; filename="transactions.csv"`,
		"Cache-Control":       "no-store",
	})
}

// tempFile создаёт файл и сразу убирает его имя из папки. Открытым он работает как обычно,
// а место освободится само, даже если приложение упадёт.
func tempFile() (*os.File, error) {
	f, err := os.CreateTemp("", "export-*.csv")
	if err != nil {
		return nil, fmt.Errorf("export file: %w", err)
	}

	if err := os.Remove(f.Name()); err != nil {
		_ = f.Close()
		return nil, fmt.Errorf("export file: %w", err)
	}

	return f, nil
}
