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

	delivery "github.com/aykokindwork/financier_tracker/internal/delivery/http"
	"github.com/aykokindwork/financier_tracker/internal/integration/rates"
	"github.com/aykokindwork/financier_tracker/internal/platform/app/config"
	"github.com/aykokindwork/financier_tracker/internal/platform/brokers/kafkax"
	"github.com/aykokindwork/financier_tracker/internal/platform/observability/logx"
	"github.com/aykokindwork/financier_tracker/internal/platform/observability/tracing"
	"github.com/aykokindwork/financier_tracker/internal/platform/storage/mongox"
	"github.com/aykokindwork/financier_tracker/internal/platform/storage/postgres"
	"github.com/aykokindwork/financier_tracker/internal/platform/web/audit"
	"github.com/aykokindwork/financier_tracker/internal/platform/web/httpx"
	"github.com/aykokindwork/financier_tracker/internal/repository"
	"github.com/aykokindwork/financier_tracker/internal/service"
	"github.com/prometheus/client_golang/prometheus/promhttp"
	"go.opentelemetry.io/contrib/instrumentation/github.com/gin-gonic/gin/otelgin"
)

const (
	auditTopic  = "http.audit"
	auditGroup  = "audit-writer"
	totalsGroup = "aggregates"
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

	closeLog, err := logx.Setup(cfg.LogFile)
	if err != nil {
		return fmt.Errorf("logs: %w", err)
	}
	defer func() { _ = closeLog() }()

	shutdownTracing, err := tracing.Setup(context.Background(), cfg.OTLPEndpoint, "finance-api")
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

	auditProducer := kafkax.NewProducer(cfg.KafkaBrokers, auditTopic)
	defer auditProducer.Close()

	auditSink := audit.NewAsyncSink(auditProducer, 1000)
	auditCtx, stopAudit := context.WithCancel(context.Background())
	auditDone := make(chan struct{})
	go func() {
		defer close(auditDone)
		auditSink.Run(auditCtx)
	}()
	defer func() {
		stopAudit()
		<-auditDone
	}()

	mongoClient, err := mongox.Open(cfg.MongoURI)
	if err != nil {
		return err
	}
	defer func() { _ = mongoClient.Disconnect(context.Background()) }()

	auditConsumer := kafkax.NewConsumer(cfg.KafkaBrokers, auditTopic, auditGroup)
	defer auditConsumer.Close()

	auditRepo := repository.NewAuditRepository(mongoClient.Database("finance").Collection("audit"))
	store := service.NewAuditStore(auditRepo)
	storeDone := make(chan struct{})
	go func() {
		defer close(storeDone)
		for {
			err := auditRepo.EnsureIndexes(ctx, 30*24*time.Hour)
			if err == nil {
				break
			}

			slog.Error("audit indexes", "err", err)
			select {
			case <-ctx.Done():
				return
			case <-time.After(5 * time.Second):
			}
		}

		auditConsumer.Run(ctx, store.Handle)
	}()
	defer func() {
		stop()
		<-storeDone
	}()

	metricsServer := &http.Server{
		Addr:    ":2112",
		Handler: promhttp.Handler(),
	}
	go func() {
		if err := metricsServer.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			slog.Error("metrics server", "err", err)
		}
	}()
	defer metricsServer.Close()

	engine := httpx.NewEngine(
		otelgin.Middleware("finance-api"),
		httpx.Metrics(),
		httpx.RequestLog(),
		httpx.Audit(auditSink),
	)

	authSvc := service.NewAuthService(repository.NewUserRepository(gdb), cfg.JWTSecret, cfg.TokenTTL)

	accountRepo := repository.NewAccountRepository(gdb)
	categoryRepo := repository.NewCategoryRepository(gdb)
	txRepo := repository.NewTransactionRepository(gdb)
	ruleRepo := repository.NewCategoryRuleRepository(gdb)

	reportRepo := repository.NewReportRepository(gdb)
	ratesClient := rates.New(cfg.RatesURL, 2*time.Second)

	delivery.Register(engine, delivery.Handler{
		DB:             sqlDB,
		Auth:           authSvc,
		Accounts:       service.NewAccountService(accountRepo),
		Categories:     service.NewCategoryService(categoryRepo),
		Transactions:   service.NewTransactionService(txRepo, accountRepo, categoryRepo),
		Import:         service.NewImportService(txRepo, accountRepo, categoryRepo, 500, cfg.ImportWorkers),
		KaspiImport:    service.NewKaspiImportService(txRepo, accountRepo, categoryRepo, ruleRepo, 500, cfg.ImportWorkers),
		ImportMaxBytes: cfg.ImportMaxBytes,
		Reports:        service.NewReportService(reportRepo),
		Summary:        service.NewSummaryService(reportRepo, rates.NewCache(ctx, ratesClient, cfg.RatesTTL)),
		Rates:          ratesClient,
	})
	srv := &http.Server{
		Addr:              cfg.HTTPAddr,
		Handler:           engine,
		ReadHeaderTimeout: 5 * time.Second,
	}

	producer := kafkax.NewProducer(cfg.KafkaBrokers, cfg.KafkaTopic)
	defer producer.Close()

	outboxRepo := repository.NewOutboxRepository(gdb)
	relay := service.NewRelay(outboxRepo, producer)
	relayDone := make(chan struct{})
	go func() {
		defer close(relayDone)
		relay.Run(ctx)
	}()
	defer func() {
		stop()
		<-relayDone
	}()

	consumer := kafkax.NewConsumer(cfg.KafkaBrokers, cfg.KafkaTopic, totalsGroup)
	defer consumer.Close()

	aggregator := service.NewAggregator(repository.NewAggregateRepository(gdb))
	consumerDone := make(chan struct{})
	go func() {
		defer close(consumerDone)
		consumer.Run(ctx, aggregator.Handle)
	}()
	defer func() {
		stop()
		<-consumerDone
	}()

	// Метрики очередей собираем отдельно: они нужны как раз тогда, когда обработка встала.
	var watchers sync.WaitGroup
	watchers.Go(func() { kafkax.WatchLag(ctx, cfg.KafkaBrokers, cfg.KafkaTopic, totalsGroup) })
	watchers.Go(func() { kafkax.WatchLag(ctx, cfg.KafkaBrokers, auditTopic, auditGroup) })
	watchers.Go(func() { service.WatchOutbox(ctx, outboxRepo) })
	defer func() {
		stop()
		watchers.Wait()
	}()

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
