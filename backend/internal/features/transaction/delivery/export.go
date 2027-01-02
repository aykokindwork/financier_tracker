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
//
//	@Summary	Скачать операции в CSV
//	@ID	exportTransactions
//	@Tags	files
//	@Produce	text/csv
//	@Param	from	query	string	false	"Первый день"	format(date)
//	@Param	to	query	string	false	"Последний день"	format(date)
//	@Param	currency	query	string	false	"Добавить суммы в этой валюте, например KZT. Тогда обе даты обязательны, период до года"
//	@Success	200	{file}	file	"CSV, UTF-8, разделитель точка с запятой"
//	@Failure	400	{object}	httpx.ErrorResponse	"invalid_day, invalid_period, invalid_currency, period_required, period_too_long, export_too_large"
//	@Failure	429	{object}	httpx.ErrorResponse	"export_in_progress"
//	@Header	429	{integer}	Retry-After	"через сколько секунд повторить"
//	@Failure	503	{object}	httpx.ErrorResponse	"export_busy"
//	@Header	503	{integer}	Retry-After	"через сколько секунд повторить"
//	@Security	Bearer
//	@Router	/transactions/export [get]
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
