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

	"github.com/aykokindwork/financier_tracker/internal/features"
	accountrepository "github.com/aykokindwork/financier_tracker/internal/features/account/repository"
	accountservice "github.com/aykokindwork/financier_tracker/internal/features/account/service"
	auditrepository "github.com/aykokindwork/financier_tracker/internal/features/audit/repository"
	auditservice "github.com/aykokindwork/financier_tracker/internal/features/audit/service"
	authrepository "github.com/aykokindwork/financier_tracker/internal/features/auth/repository"
	authservice "github.com/aykokindwork/financier_tracker/internal/features/auth/service"
	budgetrepository "github.com/aykokindwork/financier_tracker/internal/features/budget/repository"
	budgetservice "github.com/aykokindwork/financier_tracker/internal/features/budget/service"
	categoryrepository "github.com/aykokindwork/financier_tracker/internal/features/category/repository"
	categoryservice "github.com/aykokindwork/financier_tracker/internal/features/category/service"
	importerservice "github.com/aykokindwork/financier_tracker/internal/features/importer/service"
	outboxrepository "github.com/aykokindwork/financier_tracker/internal/features/outbox/repository"
	outboxservice "github.com/aykokindwork/financier_tracker/internal/features/outbox/service"
	reportrepository "github.com/aykokindwork/financier_tracker/internal/features/report/repository"
	reportservice "github.com/aykokindwork/financier_tracker/internal/features/report/service"
	transactionrepository "github.com/aykokindwork/financier_tracker/internal/features/transaction/repository"
	transactionservice "github.com/aykokindwork/financier_tracker/internal/features/transaction/service"
	"github.com/aykokindwork/financier_tracker/internal/integration/rates"
	"github.com/aykokindwork/financier_tracker/internal/platform/app/config"
	"github.com/aykokindwork/financier_tracker/internal/platform/app/mailx"
	"github.com/aykokindwork/financier_tracker/internal/platform/brokers/kafkax"
	"github.com/aykokindwork/financier_tracker/internal/platform/observability/logx"
	"github.com/aykokindwork/financier_tracker/internal/platform/observability/tracing"
	"github.com/aykokindwork/financier_tracker/internal/platform/storage/filestore"
	"github.com/aykokindwork/financier_tracker/internal/platform/storage/mongox"
	"github.com/aykokindwork/financier_tracker/internal/platform/storage/postgres"
	"github.com/aykokindwork/financier_tracker/internal/platform/web/audit"
	"github.com/aykokindwork/financier_tracker/internal/platform/web/httpx"
	"github.com/prometheus/client_golang/prometheus/promhttp"
	"go.opentelemetry.io/contrib/instrumentation/github.com/gin-gonic/gin/otelgin"
)

const (
	auditTopic  = "http.audit"
	auditGroup  = "audit-writer"
	totalsGroup = "aggregates"
	alertsGroup = "budget-alerts"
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

	auditRepo := auditrepository.NewAuditRepository(mongoClient.Database("finance").Collection("audit"))
	store := auditservice.NewAuditStore(auditRepo)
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

	userRepo := authrepository.NewUserRepository(gdb)
	authSvc := authservice.NewAuthService(userRepo, cfg.JWTSecret, cfg.AccessTTL, cfg.RefreshTTL)

	accountRepo := accountrepository.NewAccountRepository(gdb)
	categoryRepo := categoryrepository.NewCategoryRepository(gdb)
	txRepo := transactionrepository.NewTransactionRepository(gdb)
	ruleRepo := categoryrepository.NewCategoryRuleRepository(gdb)

	reportRepo := reportrepository.NewReportRepository(gdb)
	ratesClient := rates.New(cfg.RatesURL, 2*time.Second)
	rateBooks := rates.NewBooks(rates.NewCache(ctx, ratesClient, cfg.RatesTTL))

	alertSvc := budgetservice.NewAlertService(budgetrepository.NewAlertRepository(gdb))
	features.Register(engine, features.Handler{
		DB:             sqlDB,
		Auth:           authSvc,
		Accounts:       accountservice.NewAccountService(accountRepo),
		Categories:     categoryservice.NewCategoryService(categoryRepo),
		Budgets:        budgetservice.NewBudgetService(budgetrepository.NewBudgetRepository(gdb), categoryRepo),
		BudgetAlerts:   alertSvc,
		Transactions:   transactionservice.NewTransactionService(txRepo, accountRepo, categoryRepo, rateBooks),
		ExportFiles:    filestore.NewDisk(filestore.DefaultLimits()),
		Import:         importerservice.NewImportService(txRepo, accountRepo, categoryRepo, 500, cfg.ImportWorkers),
		KaspiImport:    importerservice.NewKaspiImportService(txRepo, accountRepo, categoryRepo, ruleRepo, 500, cfg.ImportWorkers),
		ImportMaxBytes: cfg.ImportMaxBytes,
		Reports:        reportservice.NewReportService(reportRepo),
		Summary:        reportservice.NewSummaryService(reportRepo, rateBooks),
		Rates:          ratesClient,
	})
	srv := &http.Server{
		Addr:              cfg.HTTPAddr,
		Handler:           engine,
		ReadHeaderTimeout: 5 * time.Second,
	}

	producer := kafkax.NewProducer(cfg.KafkaBrokers, cfg.KafkaTopic)
	defer producer.Close()

	outboxRepo := outboxrepository.NewOutboxRepository(gdb)
	relay := outboxservice.NewRelay(outboxRepo, producer)
	relayDone := make(chan struct{})
	go func() {
		defer close(relayDone)
		relay.Run(ctx)
	}()
	defer func() {
		stop()
		<-relayDone
	}()

	resetMailer := authservice.NewResetMailer(userRepo, mailx.New(cfg.SMTP), cfg.PasswordResetURL)
	mailerDone := make(chan struct{})
	go func() {
		defer close(mailerDone)
		resetMailer.Run(ctx)
	}()
	defer func() {
		stop()
		<-mailerDone
	}()

	consumer := kafkax.NewConsumer(cfg.KafkaBrokers, cfg.KafkaTopic, totalsGroup)
	defer consumer.Close()

	aggregator := reportservice.NewAggregator(reportrepository.NewAggregateRepository(gdb))
	consumerDone := make(chan struct{})
	go func() {
		defer close(consumerDone)
		consumer.Run(ctx, aggregator.Handle)
	}()
	defer func() {
		stop()
		<-consumerDone
	}()

	// Та же очередь, но другая группа: каждая получает все события и помнит своё место.
	alertConsumer := kafkax.NewConsumer(cfg.KafkaBrokers, cfg.KafkaTopic, alertsGroup)
	defer alertConsumer.Close()

	alertsDone := make(chan struct{})
	go func() {
		defer close(alertsDone)
		alertConsumer.Run(ctx, alertSvc.Handle)
	}()
	defer func() {
		stop()
		<-alertsDone
	}()

	// Метрики очередей собираем отдельно: они нужны как раз тогда, когда обработка встала.
	var watchers sync.WaitGroup
	watchers.Go(func() { kafkax.WatchLag(ctx, cfg.KafkaBrokers, cfg.KafkaTopic, totalsGroup) })
	watchers.Go(func() { kafkax.WatchLag(ctx, cfg.KafkaBrokers, cfg.KafkaTopic, alertsGroup) })
	watchers.Go(func() { kafkax.WatchLag(ctx, cfg.KafkaBrokers, auditTopic, auditGroup) })
	watchers.Go(func() { outboxservice.WatchOutbox(ctx, outboxRepo) })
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
