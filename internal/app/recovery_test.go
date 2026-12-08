package app

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"currencyquote/internal/provider"
	"currencyquote/internal/quote"
	"currencyquote/internal/storage/postgres"
	"currencyquote/internal/testutil"

	"github.com/google/uuid"
)

// retryObserver - синхронизирует тест с тайм-аутом БД и сохранением результата
type retryObserver struct {
	retry    chan struct{}
	finished chan string
}

// Attempt - принимает метрику попытки поставщика в тесте восстановления
func (o *retryObserver) Attempt(string) {}

// Finished - сообщает тесту об успешном сохранении без опроса БД
func (o *retryObserver) Finished(outcome string, _ time.Duration) {
	o.finished <- outcome
}

// DatabaseRetry - объединяет уведомления о повторах заблокированного SQL-запроса
func (o *retryObserver) DatabaseRetry() {
	select {
	case o.retry <- struct{}{}:
	default:
	}
}

// TestRecoveryAfterDatabaseTimeout - проверяет восстановление очереди после реального тайм-аута чтения БД
func TestRecoveryAfterDatabaseTimeout(t *testing.T) {
	pool := testutil.Database(t)
	store := postgres.New(pool)
	ctx := context.Background()
	op, err := store.Create(ctx, uuid.NewString(), "EUR/MXN", "startup")
	if err != nil {
		t.Fatal(err)
	}

	lock, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}

	defer lock.Rollback(ctx)

	if _, err := lock.Exec(ctx, `LOCK TABLE quote_operations IN ACCESS EXCLUSIVE MODE`); err != nil {
		t.Fatal(err)
	}

	started := make(chan struct{})
	release := make(chan struct{})

	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		close(started)

		select {
		case <-release:
			const body = `[{"base":"EUR","quote":"MXN","date":"2026-01-02","rate":20.123456789012345678}]`

			_, _ = w.Write([]byte(body))
		case <-r.Context().Done():
		}
	}))
	defer upstream.Close()

	observer := &retryObserver{
		retry:    make(chan struct{}, 1),
		finished: make(chan string, 1),
	}

	wake := make(chan struct{}, 1)
	rateProvider := provider.New(upstream.Client(), upstream.URL, 4096)
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	worker := quote.NewWorker(
		store,
		rateProvider,
		wake,
		log,
		observer,
		40*time.Millisecond,
		3*time.Second,
		time.Millisecond,
		1,
	)

	workerCtx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})

	go func() {
		defer close(done)

		worker.Run(workerCtx)
	}()

	defer func() {
		cancel()

		select {
		case <-done:
		case <-time.After(time.Second):
			t.Error("worker did not stop")
		}
	}()

	select {
	case <-observer.retry:
	case <-time.After(3 * time.Second):
		t.Fatal("database timeout did not trigger a retry")
	}

	if err := lock.Rollback(ctx); err != nil {
		t.Fatal(err)
	}

	select {
	case <-started:
	case <-time.After(3 * time.Second):
		t.Fatal("startup queue was not recovered")
	}

	if pending, err := store.ByID(ctx, op.ID); err != nil || pending.Status != "pending" {
		t.Fatalf("pending: %+v %v", pending, err)
	}

	close(release)

	select {
	case outcome := <-observer.finished:
		if outcome != "succeeded" {
			t.Fatalf("outcome: %s", outcome)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("operation was not persisted")
	}

	result, err := store.ByID(ctx, op.ID)
	if err != nil || result.Price != "20.123456789012345678" {
		t.Fatalf("result: %+v %v", result, err)
	}
}
