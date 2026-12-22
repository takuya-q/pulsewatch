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

	"github.com/takuya-q/pulsewatch/internal/checker"
	"github.com/takuya-q/pulsewatch/internal/config"
	"github.com/takuya-q/pulsewatch/internal/httpapi"
	"github.com/takuya-q/pulsewatch/internal/notifier"
	"github.com/takuya-q/pulsewatch/internal/storage/postgres"
	"github.com/takuya-q/pulsewatch/web"
)

const (
	httpReadTimeout  = 10 * time.Second
	httpWriteTimeout = 15 * time.Second
	httpIdleTimeout  = 60 * time.Second
	httpShutdownWait = 5 * time.Second
	bgShutdownWait   = 10 * time.Second
)

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))
	if err := run(logger); err != nil {
		logger.Error("pulsewatch exited with error", "error", err)
		os.Exit(1)
	}
}

func run(logger *slog.Logger) error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	pool, err := postgres.NewPool(ctx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer pool.Close()

	if err := postgres.Migrate(ctx, pool); err != nil {
		return err
	}

	store := postgres.NewStore(pool)
	httpChecker := checker.NewHTTPChecker(cfg.AllowPrivateIPs)
	defer httpChecker.CloseIdleConnections()

	webhookNotifier := notifier.NewWebhookNotifier(cfg.AllowPrivateIPs, cfg.NotifyConcurrency, logger)
	defer webhookNotifier.CloseIdleConnections()

	workerPool := checker.NewPool(httpChecker, store, webhookNotifier, cfg.WorkerCount, logger)
	scheduler := checker.NewScheduler(store, workerPool, cfg.SchedulerTick, logger)

	apiServer := httpapi.NewServer(store, cfg.JWTSecret, cfg.AllowPrivateIPs, logger)
	apiServer.SetUIHandler(web.Handler())
	httpServer := &http.Server{
		Addr:         cfg.HTTPAddr,
		Handler:      apiServer.Handler(),
		ReadTimeout:  httpReadTimeout,
		WriteTimeout: httpWriteTimeout,
		IdleTimeout:  httpIdleTimeout,
	}

	workerPool.Start(ctx)

	schedDone := make(chan struct{})
	go func() {
		defer close(schedDone)
		scheduler.Run(ctx)
	}()

	errCh := make(chan error, 1)
	go func() {
		logger.Info("http server listening", "addr", cfg.HTTPAddr)
		if serveErr := httpServer.ListenAndServe(); serveErr != nil && !errors.Is(serveErr, http.ErrServerClosed) {
			errCh <- serveErr
		}
	}()

	var serveErr error
	select {
	case <-ctx.Done():
		logger.Info("shutdown signal received")
	case serveErr = <-errCh:
		logger.Error("http server failed", "error", serveErr)
	}

	shutdownCtx, cancelHTTP := context.WithTimeout(context.Background(), httpShutdownWait)
	defer cancelHTTP()
	if err := httpServer.Shutdown(shutdownCtx); err != nil {
		logger.Warn("http server shutdown error", "error", err)
	}

	stop()
	<-schedDone

	bgDone := make(chan struct{})
	go func() {
		defer close(bgDone)
		workerPool.Wait()
		webhookNotifier.Wait()
	}()

	select {
	case <-bgDone:
		logger.Info("background workers drained")
	case <-time.After(bgShutdownWait):
		logger.Warn("background shutdown timed out", "timeout", bgShutdownWait.String())
	}

	return serveErr
}
