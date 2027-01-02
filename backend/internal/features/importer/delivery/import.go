package delivery

import (
	"context"
	"errors"
	"io"
	"mime/multipart"
	"net/http"
	"strings"

	"github.com/aykokindwork/financier_tracker/internal/features/importer/model"
	"github.com/aykokindwork/financier_tracker/internal/features/importer/schema"
	"github.com/aykokindwork/financier_tracker/internal/platform/app/apperr"
	"github.com/aykokindwork/financier_tracker/internal/platform/web/httpx"
	"github.com/gin-gonic/gin"
)

type ImportService interface {
	Import(ctx context.Context, userID int64, key string, src io.Reader) (model.ImportResult, error)
}

type ImportHandler struct {
	svc      ImportService
	maxBytes int64
}

func toImportResponse(r model.ImportResult) schema.ImportResponse {
	errs := make([]schema.ImportRowError, 0, len(r.Errors))
	for _, e := range r.Errors {
		errs = append(errs, schema.ImportRowError{
			Line:    e.Line,
			Code:    e.Code,
			Message: e.Message,
		})
	}

	return schema.ImportResponse{
		TotalRows:  r.TotalRows,
		Imported:   r.Imported,
		Duplicates: r.Duplicates,
		Failed:     r.Failed,
		Errors:     errs,
	}
}

// formFile достаёт файл из multipart-поля file. Закрыть его должен вызывающий.
func formFile(c *gin.Context, maxBytes int64) (multipart.File, int64, error) {
	// Лимит на весь запрос (файл чуть меньше из-за служебных частей multipart).
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, maxBytes)

	fh, err := c.FormFile("file")
	if err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) || strings.Contains(err.Error(), "request body too large") {
			return nil, 0, apperr.ErrFileTooLarge
		}

		return nil, 0, apperr.ErrFileRequired
	}

	f, err := fh.Open()
	return f, fh.Size, err
}

// Import загружает CSV.
//
//	@Summary	Загрузить операции из CSV
//	@Description	Строки с ошибками пропускаются и перечислены в errors, остальные сохраняются.
//	@ID	importCSV
//	@Tags	files
//	@Accept	mpfd
//	@Produce	json
//	@Param	Idempotency-Key	header	string	true	"Любая уникальная строка. Повтор с тем же ключом не создаст вторую запись"	maxlength(255)
//	@Param	file	formData	file	true	"CSV с колонками occurred_at,account,category,amount,description"
//	@Success	200	{object}	schema.ImportResponse
//	@Failure	400	{object}	httpx.ErrorResponse	"file_required, csv_invalid_header, csv_wrong_delimiter, idempotency_key_required, idempotency_key_invalid"
//	@Failure	404	{object}	httpx.ErrorResponse	"account_not_found, category_not_found: удалили во время загрузки"
//	@Failure	413	{object}	httpx.ErrorResponse	"file_too_large"
//	@Security	Bearer
//	@Router	/transactions/import [post]
func (h *ImportHandler) Import(c *gin.Context) {
	f, _, err := formFile(c, h.maxBytes)
	if err != nil {
		_ = c.Error(err)
		return
	}
	defer f.Close()

	res, err := h.svc.Import(c.Request.Context(), httpx.UserID(c), c.GetHeader("Idempotency-Key"), f)
	if err != nil {
		_ = c.Error(err)
		return
	}

	c.JSON(http.StatusOK, toImportResponse(res))
}

// Register подключает оба импорта. maxBytes ограничивает размер файла.
func Register(r gin.IRoutes, csv ImportService, kaspi KaspiImportService, maxBytes int64) {
	ch := &ImportHandler{svc: csv, maxBytes: maxBytes}
	r.POST("/transactions/import", ch.Import)

	kh := &KaspiImportHandler{svc: kaspi, maxBytes: maxBytes}
	r.POST("/transactions/import/kaspi", kh.Import)
}
