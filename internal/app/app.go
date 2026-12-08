package app

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"

	"currencyquote/internal/config"
	"currencyquote/internal/quote"

	"github.com/jackc/pgx/v5/pgxpool"
)

// App - владеет собранными ресурсами и управляет ограниченной по времени остановкой
type App struct {
	config    config.Config
	log       *slog.Logger
	server    *http.Server
	worker    *quote.Worker
	pool      *pgxpool.Pool
	transport *http.Transport
}

// New - принимает владение ресурсами после успешной сборки приложения
func New(
	cfg config.Config,
	log *slog.Logger,
	gateway http.Handler,
	worker *quote.Worker,
	pool *pgxpool.Pool,
	transport *http.Transport,
	metrics http.Handler,
	wrap func(http.Handler) http.Handler,
) *App {
	a := &App{
		config:    cfg,
		log:       log,
		worker:    worker,
		pool:      pool,
		transport: transport,
	}

	mux := http.NewServeMux()
	mux.Handle("GET /metrics", metrics)
	mux.Handle("/", gateway)

	a.server = &http.Server{
		Addr:              cfg.HTTPAddr,
		Handler:           wrap(mux),
		ReadHeaderTimeout: cfg.ReadHeaderTimeout,
		ReadTimeout:       cfg.HTTPTimeout,
		WriteTimeout:      cfg.HTTPTimeout,
		IdleTimeout:       cfg.IdleTimeout,
	}

	return a
}

// Run - обслуживает запросы и очередь до отмены или ошибки HTTP-сервера
func (a *App) Run(ctx context.Context) error {
	defer a.pool.Close()
	defer a.transport.CloseIdleConnections()

	listener, err := net.Listen("tcp", a.config.HTTPAddr)
	if err != nil {
		return fmt.Errorf("listen HTTP: %w", err)
	}

	workerCtx, stopWorker := context.WithCancel(context.Background())
	defer stopWorker()

	workerDone := make(chan struct{})

	go func() {
		defer close(workerDone)

		a.worker.Run(workerCtx)
	}()

	serverDone := make(chan error, 1)

	go func() {
		serverDone <- a.server.Serve(listener)
	}()

	a.log.Info("application started", "http_addr", listener.Addr().String())

	var serveErr error

	select {
	case <-ctx.Done():
	case serveErr = <-serverDone:
	}

	stopWorker()

	shutdownCtx, cancel := context.WithTimeout(context.Background(), a.config.ShutdownTimeout)
	defer cancel()

	shutdownErr := a.server.Shutdown(shutdownCtx)
	if shutdownErr != nil {
		_ = a.server.Close()
	}

	select {
	case <-workerDone:
	case <-shutdownCtx.Done():
		return fmt.Errorf("stop worker: %w", shutdownCtx.Err())
	}

	if serveErr == nil {
		select {
		case serveErr = <-serverDone:
		case <-shutdownCtx.Done():
			return fmt.Errorf("stop HTTP server: %w", shutdownCtx.Err())
		}
	}

	if serveErr != nil && !errors.Is(serveErr, http.ErrServerClosed) {
		return fmt.Errorf("serve HTTP: %w", serveErr)
	}

	if shutdownErr != nil {
		return fmt.Errorf("shutdown HTTP: %w", shutdownErr)
	}

	a.log.Info("application stopped")

	return nil
}
