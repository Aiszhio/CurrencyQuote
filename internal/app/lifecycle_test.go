package app

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net"
	"net/http"
	"strings"
	"testing"
	"time"

	"currencyquote/internal/config"
	"currencyquote/internal/quote"
	"currencyquote/internal/storage/postgres"
	"currencyquote/internal/testutil"

	"github.com/jackc/pgx/v5/pgxpool"
)

// blockedProvider - удерживает воркер во внешнем запросе до остановки приложения
type blockedProvider struct {
	started chan struct{}
}

// Fetch - сообщает о начале работы и ожидает отмены контекста
func (p *blockedProvider) Fetch(ctx context.Context, _ string) (quote.Rate, error) {
	close(p.started)
	<-ctx.Done()

	return quote.Rate{}, ctx.Err()
}

// testObserver - принимает метрики в тестах жизненного цикла приложения
type testObserver struct{}

// Attempt - реализует приём метрик воркера в тестах жизненного цикла
func (testObserver) Attempt(string) {}

// Finished - реализует приём метрик воркера в тестах жизненного цикла
func (testObserver) Finished(string, time.Duration) {}

// DatabaseRetry - реализует приём метрик воркера в тестах жизненного цикла
func (testObserver) DatabaseRetry() {}

// TestShutdownDuringActiveWork - проверяет остановку HTTP, gateway, воркера и освобождение соединений БД
func TestShutdownDuringActiveWork(t *testing.T) {
	pool := testutil.Database(t)
	verificationPool, err := pgxpool.NewWithConfig(context.Background(), pool.Config())
	if err != nil {
		t.Fatal(err)
	}

	defer verificationPool.Close()

	store := postgres.New(pool)
	wake := make(chan struct{}, 1)
	service := quote.NewService(store, wake, 2, time.Millisecond, time.Second)
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	p := &blockedProvider{started: make(chan struct{})}
	worker := quote.NewWorker(
		store,
		p,
		wake,
		log,
		testObserver{},
		time.Second,
		10*time.Second,
		time.Millisecond,
		1,
	)

	gateway, err := NewGateway(context.Background(), NewQuotes(service, log), 4096, time.Second)
	if err != nil {
		t.Fatal(err)
	}

	cfg := config.Config{
		HTTPAddr:          "127.0.0.1:0",
		DBTimeout:         time.Second,
		HTTPTimeout:       2 * time.Second,
		ReadHeaderTimeout: time.Second,
		IdleTimeout:       time.Second,
		ShutdownTimeout:   2 * time.Second,
	}

	a := New(
		cfg,
		log,
		gateway,
		worker,
		pool,
		&http.Transport{},
		http.NotFoundHandler(),
		func(handler http.Handler) http.Handler {
			return handler
		},
	)

	listening := make(chan string, 1)
	a.server.BaseContext = func(listener net.Listener) context.Context {
		listening <- listener.Addr().String()

		return context.Background()
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	done := make(chan error, 1)

	go func() {
		done <- a.Run(ctx)
	}()

	var address string

	select {
	case address = <-listening:
	case <-time.After(3 * time.Second):
		t.Fatal("HTTP listener did not start")
	}

	client := &http.Client{Timeout: time.Second}
	defer client.CloseIdleConnections()

	response, err := client.Post(
		"http://"+address+"/update",
		"application/json",
		strings.NewReader(`{"pair":"EUR/MXN"}`),
	)
	if err != nil {
		t.Fatal(err)
	}

	var op struct {
		ID     string `json:"id"`
		Status string `json:"status"`
	}

	decodeErr := json.NewDecoder(response.Body).Decode(&op)
	response.Body.Close()

	if decodeErr != nil || response.StatusCode != 202 || op.Status != "pending" {
		t.Fatalf("POST: %+v %d %v", op, response.StatusCode, decodeErr)
	}

	select {
	case <-p.started:
	case <-time.After(time.Second):
		t.Fatal("worker did not start")
	}

	response, err = client.Get("http://" + address + "/readyz")
	if err != nil {
		t.Fatal(err)
	}

	response.Body.Close()

	if response.StatusCode != 200 {
		t.Fatalf("readiness %d", response.StatusCode)
	}

	cancel()

	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("application shutdown exceeded its budget")
	}

	if pool.Stat().TotalConns() != 0 {
		t.Fatalf("pool leaked %d connections", pool.Stat().TotalConns())
	}

	pending, err := postgres.New(verificationPool).ByID(context.Background(), op.ID)
	if err != nil || pending.Status != "pending" {
		t.Fatalf("shutdown state: %+v %v", pending, err)
	}
}
