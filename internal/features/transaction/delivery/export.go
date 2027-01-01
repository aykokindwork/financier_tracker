package delivery

import (
	"context"
	"io"

	"github.com/gin-gonic/gin"

	"github.com/aykokindwork/financier_tracker/internal/features/transaction/schema"
	"github.com/aykokindwork/financier_tracker/internal/platform/storage/filestore"
	"github.com/aykokindwork/financier_tracker/internal/platform/web/httpx"
)

// FileStore хранит готовый файл, пока его не скачают. Сейчас это диск сервера. Для S3 нужна другая
// реализация, которая в Send ответит ссылкой, а обработчик и сборка CSV не изменятся.
type FileStore interface {
	Save(ctx context.Context, userID int64, write func(io.Writer) error) (filestore.File, error)
}

// Export сначала собирает весь файл и только потом отдаёт. Поэтому медленное скачивание
// не держит соединение с базой, а ошибка базы не превращается в обрезанный файл.
func (h *TransactionHandler) Export(c *gin.Context) {
	var q schema.ExportQuery
	if !httpx.BindQuery(c, &q) {
		return
	}

	ctx, userID := c.Request.Context(), httpx.UserID(c)
	write, err := h.svc.Export(ctx, userID, q.Export)
	if err != nil {
		_ = c.Error(err)
		return
	}

	f, err := h.files.Save(ctx, userID, write)
	if err != nil {
		_ = c.Error(err)
		return
	}
	defer f.Close()

	if err := f.Send(c.Writer, c.Request, "transactions.csv", "text/csv; charset=utf-8"); err != nil {
		_ = c.Error(err)
	}
}
