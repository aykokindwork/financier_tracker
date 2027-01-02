package delivery

import (
	"context"
	"io"
	"net/http"
	"strconv"

	"github.com/aykokindwork/financier_tracker/internal/features/importer/model"
	"github.com/aykokindwork/financier_tracker/internal/features/importer/schema"
	"github.com/aykokindwork/financier_tracker/internal/platform/app/apperr"
	"github.com/aykokindwork/financier_tracker/internal/platform/web/httpx"
	"github.com/gin-gonic/gin"
)

type KaspiImportService interface {
	Preview(ctx context.Context, userID, accountID int64, src io.ReaderAt, size int64) (model.KaspiPreview, error)
	Import(ctx context.Context, userID, accountID int64, src io.ReaderAt, size int64) (model.ImportResult, error)
}

type KaspiImportHandler struct {
	svc      KaspiImportService
	maxBytes int64
}

func (h *KaspiImportHandler) Import(c *gin.Context) {
	// Требуем указать явно: иначе опечатка в имени параметра незаметно записала бы операции.
	dryRun := c.Query("dry_run")
	if dryRun != "true" && dryRun != "false" {
		_ = c.Error(apperr.ErrKaspiDryRun)
		return
	}

	f, size, err := formFile(c, h.maxBytes)
	if err != nil {
		_ = c.Error(err)
		return
	}
	defer f.Close()

	accountID, err := strconv.ParseInt(c.PostForm("account_id"), 10, 64)
	if err != nil || accountID <= 0 {
		_ = c.Error(apperr.ErrKaspiAccountID)
		return
	}

	if dryRun == "false" {
		res, err := h.svc.Import(c.Request.Context(), httpx.UserID(c), accountID, f, size)
		if err != nil {
			_ = c.Error(err)
			return
		}

		c.JSON(http.StatusOK, schema.KaspiImportResponse{
			ImportResponse: toImportResponse(res),
			Pending:        res.Pending,
			Uncategorized:  res.Uncategorized,
			Similar:        res.Similar,
			Balance:        toKaspiBalance(res.Balance),
		})
		return
	}

	res, err := h.svc.Preview(c.Request.Context(), httpx.UserID(c), accountID, f, size)
	if err != nil {
		_ = c.Error(err)
		return
	}

	c.JSON(http.StatusOK, toKaspiPreviewResponse(res))
}

func toKaspiBalance(b *model.KaspiBalance) *schema.KaspiBalance {
	if b == nil {
		return nil
	}

	return &schema.KaspiBalance{
		Date:           b.Date.Format("2006-01-02"),
		Statement:      b.Statement,
		Account:        b.Account,
		Difference:     b.Account - b.Statement,
		OpeningUpdated: b.OpeningUpdated,
	}
}

func toKaspiPreviewResponse(p model.KaspiPreview) schema.KaspiPreviewResponse {
	out := schema.KaspiPreviewResponse{
		TotalRows:  p.TotalRows,
		Pending:    p.Pending,
		Failed:     p.Failed,
		Similar:    p.Similar,
		Errors:     make([]schema.ImportRowError, 0, len(p.Errors)),
		Operations: make([]schema.KaspiOperation, 0, len(p.Operations)),
		Balance:    toKaspiBalance(p.Balance),
	}

	for _, e := range p.Errors {
		out.Errors = append(out.Errors, schema.ImportRowError{
			Line:    e.Line,
			Code:    e.Code,
			Message: e.Message,
		})
	}

	if p.Totals != nil {
		out.Totals = &schema.KaspiTotals{
			Expected: p.Totals.Expected,
			Actual:   p.Totals.Actual,
			Match:    p.Totals.Match,
		}
	}

	for _, op := range p.Operations {
		var similar *int64
		if op.SimilarTo != 0 {
			similar = &op.SimilarTo
		}

		out.Operations = append(out.Operations, schema.KaspiOperation{
			Line:        op.Row,
			OccurredAt:  op.OccurredAt,
			Kind:        op.Kind,
			Amount:      op.Amount,
			Type:        op.Type,
			Description: op.Description,
			Category:    op.Category,
			Duplicate:   op.Duplicate,
			SimilarTo:   similar,
		})
	}

	return out
}
