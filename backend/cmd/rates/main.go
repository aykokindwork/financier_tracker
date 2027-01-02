// Сервис rates: официальные курсы Нацбанка Казахстана на любую дату.
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"sync"
	"syscall"
	"time"

	"github.com/prometheus/client_golang/prometheus/promhttp"
	"go.opentelemetry.io/contrib/instrumentation/github.com/gin-gonic/gin/otelgin"

	"github.com/aykokindwork/financier_tracker/internal/integration/ratesvc"
	"github.com/aykokindwork/financier_tracker/internal/platform/app/config"
	"github.com/aykokindwork/financier_tracker/internal/platform/observability/logx"
	"github.com/aykokindwork/financier_tracker/internal/platform/observability/tracing"
	"github.com/aykokindwork/financier_tracker/internal/platform/storage/postgres"
	"github.com/aykokindwork/financier_tracker/internal/platform/web/httpx"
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

	cfg, err := config.LoadRates()
	if err != nil {
		return err
	}

	closeLog, err := logx.Setup(cfg.LogFile)
	if err != nil {
		return fmt.Errorf("logs: %w", err)
	}
	defer func() { _ = closeLog() }()

	shutdownTracing, err := tracing.Setup(context.Background(), cfg.OTLPEndpoint, "rates")
	if err != nil {
		return fmt.Errorf("tracing: %w", err)
	}
	defer func() {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_ = shutdownTracing(ctx)
	}()

	gdb, sqlDB, err := postgres.Open(ctx, cfg.DBDSN)
	if err != nil {
		return err
	}
	defer sqlDB.Close()

	store := ratesvc.NewStore(gdb)
	loader := ratesvc.NewLoader(ratesvc.NewBank(cfg.BankURL), store)
	var background sync.WaitGroup
	background.Go(func() { loader.Run(ctx) })
	background.Go(func() { ratesvc.WatchAge(ctx, store) })
	defer func() {
		stop()
		background.Wait()
	}()

	engine := httpx.NewEngine(otelgin.Middleware("rates"), httpx.Metrics(), httpx.RequestLog())
	ratesvc.NewHandler(store, loader).Register(engine)
	servers := []*http.Server{
		{Addr: cfg.Addr, Handler: engine, ReadHeaderTimeout: 5 * time.Second},
		{Addr: cfg.MetricsAddr, Handler: promhttp.Handler(), ReadHeaderTimeout: 5 * time.Second},
	}
	errCh := make(chan error, len(servers))
	for _, srv := range servers {
		go func() {
			if err := srv.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
				errCh <- err
			}
		}()
	}

	select {
	case err = <-errCh:
	case <-ctx.Done():
	}

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	for _, srv := range servers {
		err = errors.Join(err, srv.Shutdown(shutdownCtx))
	}

	return err
}
