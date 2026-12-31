package service

import (
	"context"
	"time"

	"github.com/aykokindwork/financier_tracker/internal/features/report/model"
)

type ReportRepo interface {
	ByCategory(ctx context.Context, userID int64, f model.ReportFilter) ([]model.CategoryTotal, error)
	Monthly(ctx context.Context, userID int64, month time.Time) ([]model.CategoryTotal, error)
}

type ReportService struct{ repo ReportRepo }

func NewReportService(repo ReportRepo) *ReportService {
	return &ReportService{repo: repo}
}

func (s *ReportService) ByCategory(
	ctx context.Context,
	userID int64,
	f model.ReportFilter,
) ([]model.CategoryTotal, error) {
	return s.repo.ByCategory(ctx, userID, f)
}

func (s *ReportService) Monthly(
	ctx context.Context,
	userID int64,
	month time.Time,
) ([]model.CategoryTotal, error) {
	return s.repo.Monthly(ctx, userID, month)
}
