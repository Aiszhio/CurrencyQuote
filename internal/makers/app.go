package makers

import (
	"context"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"

	"currencyquote/internal/app"
	"currencyquote/internal/config"
	"currencyquote/internal/provider"
	"currencyquote/internal/quote"
	"currencyquote/internal/storage/postgres"

	"github.com/jackc/pgx/v5/pgxpool"
)

// Logger - создаёт настроенный структурированный логгер до открытия ресурсов
func Logger(cfg config.Config) *slog.Logger {
	options := &slog.HandlerOptions{Level: cfg.LogLevel}

	if cfg.LogFormat == "text" {
		return slog.New(slog.NewTextHandler(os.Stdout, options))
	}

	return slog.New(slog.NewJSONHandler(os.Stdout, options))
}

// New - соединяет зависимости и передаёт владение ресурсами приложению
func New(ctx context.Context, cfg config.Config, log *slog.Logger) (*app.App, error) {
	poolConfig, err := pgxpool.ParseConfig(cfg.DatabaseURL)
	if err != nil {
		return nil, fmt.Errorf("parse PostgreSQL configuration: %w", err)
	}

	poolConfig.MaxConns = cfg.DBMaxConns
	poolConfig.MinConns = cfg.DBMinConns
	poolConfig.MaxConnLifetime = cfg.DBMaxLifetime
	poolConfig.MaxConnIdleTime = cfg.DBMaxIdle
	poolConfig.ConnConfig.ConnectTimeout = cfg.DBTimeout
	poolConfig.ConnConfig.RuntimeParams["application_name"] = "currencyquote"

	pool, err := pgxpool.NewWithConfig(ctx, poolConfig)
	if err != nil {
		return nil, fmt.Errorf("create PostgreSQL pool: %w", err)
	}

	owned := true

	defer func() {
		if owned {
			pool.Close()
		}
	}()

	checkCtx, cancel := context.WithTimeout(ctx, cfg.DBTimeout)
	defer cancel()

	if err := pool.Ping(checkCtx); err != nil {
		return nil, fmt.Errorf("connect PostgreSQL: %w", err)
	}

	dialer := &net.Dialer{
		Timeout:   cfg.ProviderTimeout,
		KeepAlive: cfg.IdleTimeout,
	}

	transport := &http.Transport{
		Proxy:                 http.ProxyFromEnvironment,
		DialContext:           dialer.DialContext,
		TLSHandshakeTimeout:   cfg.ProviderTimeout,
		ResponseHeaderTimeout: cfg.ProviderTimeout,
		IdleConnTimeout:       cfg.IdleTimeout,
		MaxIdleConns:          2,
		MaxIdleConnsPerHost:   2,
		MaxConnsPerHost:       2,
		ForceAttemptHTTP2:     true,
	}

	client := &http.Client{
		Transport: transport,
		Timeout:   cfg.ProviderTimeout,
	}

	store := postgres.New(pool)
	wake := make(chan struct{}, 1)
	service := quote.NewService(store, wake, cfg.SubmitAttempts, cfg.RetryDelay, cfg.DBTimeout)

	metrics := NewMetrics()
	rateProvider := provider.New(client, cfg.ProviderURL, cfg.ProviderMaxBytes)
	worker := quote.NewWorker(
		store,
		rateProvider,
		wake,
		log,
		metrics,
		cfg.DBTimeout,
		cfg.ProviderTimeout,
		cfg.RetryDelay,
		cfg.ProviderAttempts,
	)

	quotes := app.NewQuotes(service, log)
	gateway, err := app.NewGateway(ctx, quotes, cfg.MaxBodyBytes, cfg.HTTPTimeout)
	if err != nil {
		transport.CloseIdleConnections()

		return nil, fmt.Errorf("register gateway: %w", err)
	}

	application := app.New(
		cfg,
		log,
		gateway,
		worker,
		pool,
		transport,
		metrics.Handler(),
		metrics.Wrap,
	)

	owned = false

	return application, nil
}
