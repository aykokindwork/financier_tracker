package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/aykokindwork/financier_tracker/internal/config"
	delivery "github.com/aykokindwork/financier_tracker/internal/delivery/http"
	"github.com/aykokindwork/financier_tracker/internal/platform/postgres"
)

func main() {
	if err := run(); err != nil {
		slog.Error("fatal", "err", err)
		os.Exit(1)
	}
}

func run() error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	cfg, err := config.Load()
	if err != nil {
		return err
	}

	_, sqlDB, err := postgres.Open(ctx, cfg.DBDSN) // gorm.DB пригодится со дня 2
	if err != nil {
		return err
	}
	defer sqlDB.Close()

	srv := &http.Server{
		Addr:              cfg.HTTPAddr,
		Handler:           delivery.NewRouter(sqlDB),
		ReadHeaderTimeout: 5 * time.Second,
	}

	errCh := make(chan error, 1)
	go func() {
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
	}()

	select {
	case err := <-errCh:
		return err
	case <-ctx.Done():
	}

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	return srv.Shutdown(shutdownCtx)
}
