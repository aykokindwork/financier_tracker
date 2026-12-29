package http

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"

	"github.com/aykokindwork/financier_tracker/internal/model"
	"github.com/aykokindwork/financier_tracker/internal/platform/app/apperr"
	"github.com/aykokindwork/financier_tracker/internal/platform/web/httpx"
	"github.com/aykokindwork/financier_tracker/internal/schema"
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

func (h *ImportHandler) Import(c *gin.Context) {
	// Лимит на весь запрос (файл чуть меньше из-за служебных частей multipart).
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, h.maxBytes)

	fh, err := c.FormFile("file")
	if err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) || strings.Contains(err.Error(), "request body too large") {
			_ = c.Error(apperr.ErrFileTooLarge)
			return
		}

		_ = c.Error(apperr.ErrFileRequired)
		return
	}

	f, err := fh.Open()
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
