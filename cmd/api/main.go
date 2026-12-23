package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"example.com/order-service/internal/config"
	"example.com/order-service/internal/handler"
	"example.com/order-service/internal/repository/postgres"
	"example.com/order-service/internal/service"
	"example.com/order-service/internal/worker"
)

// @title Order Service API
// @version 2.0
// @description Заказы и история статусов хранятся в PostgreSQL. Цены и сумма указаны в копейках.
// @description Все ошибки приходят в формате {"error": "...", "code": "..."}.
// @BasePath /
func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	if err := run(logger); nil != err {
		logger.Error("application stopped", "error", err)
		os.Exit(1)
	}
}

func run(logger *slog.Logger) error {
	cfg, err := config.Load()
	if nil != err {
		return err
	}

	signals, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	db, err := openDB(signals, cfg)
	if nil != err {
		return err
	}

	// Работники нужны до завершения активных HTTP-запросов.
	jobs, stopJobs := context.WithCancel(context.Background())
	pool := worker.Start(jobs, cfg.Workers, cfg.QueueSize, logger)
	repo := postgres.NewOrderRepository(db, cfg.DBTimeout)
	svc := service.NewOrderService(repo, pool.Enqueue)
	server := &http.Server{
		Addr:              cfg.Address,
		Handler:           handler.NewRouter(svc, logger),
		ReadHeaderTimeout: 5 * time.Second,
	}

	serverErrors := make(chan error, 1)
	go func() {
		logger.Info("starting HTTP server", "address", cfg.Address)
		serverErrors <- server.ListenAndServe()
	}()

	var listenErr error
	select {
	case <-signals.Done():
	case listenErr = <-serverErrors:
	}

	logger.Info("shutdown started")
	shutdown, cancelShutdown := context.WithTimeout(context.Background(), cfg.ShutdownTimeout)
	defer cancelShutdown()

	err = stopHTTP(shutdown, server)
	// После сигнала ещё нужно дождаться возврата из ListenAndServe.
	if nil == listenErr {
		listenErr = <-serverErrors
	}
	if !errors.Is(listenErr, http.ErrServerClosed) {
		logger.Error("HTTP server stopped", "error", listenErr)
		err = listenErr
	}

	stopJobs()
	select {
	case <-pool.Done():
		logger.Info("workers stopped")
	case <-shutdown.Done():
		if nil == err {
			err = shutdown.Err()
		}
	}

	if closeErr := db.Close(); nil != closeErr {
		logger.Error("close database", "error", closeErr)
		if nil == err {
			err = closeErr
		}
	}

	logger.Info("shutdown finished", "error", err)
	return err
}

func stopHTTP(ctx context.Context, server *http.Server) error {
	if err := server.Shutdown(ctx); nil != err {
		// После таймаута активные запросы больше не должны удерживать соединения.
		return errors.Join(fmt.Errorf("HTTP shutdown: %w", err), server.Close())
	}

	return nil
}
