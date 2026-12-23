package service

import (
	"context"

	"github.com/aykokindwork/financier_tracker/internal/model"
)

type ReportRepo interface {
	ByCategory(ctx context.Context, userID int64, f model.ReportFilter) ([]model.CategoryTotal, error)
}

type ReportService struct{ repo ReportRepo }

func NewReportService(repo ReportRepo) *ReportService { return &ReportService{repo: repo} }

func (s *ReportService) ByCategory(ctx context.Context, userID int64, f model.ReportFilter) ([]model.CategoryTotal, error) {
	return s.repo.ByCategory(ctx, userID, f)
}
