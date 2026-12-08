package postgres

import (
	"context"
	"errors"
	"sync"
	"testing"

	"currencyquote/internal/quote"
	"currencyquote/internal/testutil"

	"github.com/google/uuid"
)

// TestConcurrentCreate - проверяет уникальность ключа при конкурентных соединениях с PostgreSQL
func TestConcurrentCreate(t *testing.T) {
	pool := testutil.Database(t)
	s := New(pool)
	ctx := context.Background()
	const count = 32
	ids := make(chan string, count)
	errs := make(chan error, count)
	start := make(chan struct{})
	var group sync.WaitGroup

	for i := 0; i < count; i++ {
		group.Add(1)

		go func() {
			defer group.Done()

			<-start
			op, err := s.Create(ctx, uuid.NewString(), "EUR/MXN", "client:same")
			ids <- op.ID
			errs <- err
		}()
	}

	close(start)
	group.Wait()
	close(ids)
	close(errs)

	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}

	id := ""

	for value := range ids {
		if id == "" {
			id = value
		}

		if value != id {
			t.Fatalf("multiple operations: %s and %s", id, value)
		}
	}

	var rows int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM quote_operations`).Scan(&rows); err != nil || rows != 1 {
		t.Fatalf("saved rows: %d, %v", rows, err)
	}

	if _, err := s.Create(ctx, uuid.NewString(), "USD/MXN", "client:same"); !errors.Is(err, quote.ErrConflict) {
		t.Fatalf("conflict: %v", err)
	}

	if err := s.Complete(ctx, id, quote.Rate{}, "provider unavailable"); err != nil {
		t.Fatal(err)
	}

	replay, err := s.Create(ctx, uuid.NewString(), "EUR/MXN", "client:same")
	if err != nil || replay.ID != id || replay.Status != "failed" {
		t.Fatalf("terminal replay: %+v %v", replay, err)
	}
}

// TestHistoryAndSaveOrder - проверяет состояния, точность цены и приоритет порядка успешных сохранений
func TestHistoryAndSaveOrder(t *testing.T) {
	pool := testutil.Database(t)
	s := New(pool)
	ctx := context.Background()
	first, err := s.Create(ctx, uuid.NewString(), "EUR/MXN", "one")
	if err != nil {
		t.Fatal(err)
	}

	if _, err := s.ByPair(ctx, "EUR/MXN"); !errors.Is(err, quote.ErrNotFound) {
		t.Fatal("pair exists before first success")
	}

	firstRate := quote.Rate{
		Price: "20.123456789012345678",
		Date:  "2026-12-01",
	}

	if err := s.Complete(ctx, first.ID, firstRate, ""); err != nil {
		t.Fatal(err)
	}

	old, err := s.ByID(ctx, first.ID)
	if err != nil {
		t.Fatal(err)
	}

	if old.Price != firstRate.Price || old.UpdatedAt == nil || old.ProviderDate != firstRate.Date {
		t.Fatalf("exact result: %+v %v", old, err)
	}

	second, err := s.Create(ctx, uuid.NewString(), "EUR/MXN", "two")
	if err != nil {
		t.Fatal(err)
	}

	if latest, _ := s.ByPair(ctx, "EUR/MXN"); latest.ID != first.ID {
		t.Fatal("pending replaced success")
	}

	if err := s.Complete(ctx, second.ID, quote.Rate{Price: "19.25", Date: "2026-01-01"}, ""); err != nil {
		t.Fatal(err)
	}

	latest, _ := s.ByPair(ctx, "EUR/MXN")
	if latest.ID != second.ID {
		t.Fatal("provider date took precedence over save order")
	}

	// Повтор записи с неопределённым исходом не должен менять время и порядок уже сохранённого успеха
	if err := s.Complete(ctx, first.ID, quote.Rate{Price: "99", Date: "2026-12-02"}, ""); err != nil {
		t.Fatal(err)
	}

	unchanged, _ := s.ByID(ctx, first.ID)
	if unchanged.Price != old.Price || !unchanged.UpdatedAt.Equal(*old.UpdatedAt) {
		t.Fatal("terminal history changed")
	}

	if op, _ := s.ByPair(ctx, "EUR/MXN"); op.ID != second.ID {
		t.Fatal("save retry changed ordering")
	}

	third, err := s.Create(ctx, uuid.NewString(), "EUR/MXN", "three")
	if err != nil {
		t.Fatal(err)
	}

	if err := s.Complete(ctx, third.ID, quote.Rate{}, "upstream timed out"); err != nil {
		t.Fatal(err)
	}

	if op, _ := s.ByPair(ctx, "EUR/MXN"); op.ID != second.ID {
		t.Fatal("failure replaced success")
	}

	if _, err := s.ByID(ctx, uuid.NewString()); !errors.Is(err, quote.ErrNotFound) {
		t.Fatalf("unknown id: %v", err)
	}
}

// TestMigrationRoundTrip - проверяет откат и применение версионируемой миграции в отдельной схеме
func TestMigrationRoundTrip(t *testing.T) {
	pool := testutil.Database(t)
	ctx := context.Background()
	testutil.Migrate(t, pool, "down")

	var exists bool

	const tableQuery = `SELECT to_regclass('quote_operations') IS NOT NULL`

	if err := pool.QueryRow(ctx, tableQuery).Scan(&exists); err != nil || exists {
		t.Fatalf("rollback: %v %v", exists, err)
	}

	testutil.Migrate(t, pool, "up")

	if _, err := New(pool).Create(ctx, uuid.NewString(), "EUR/USD", "after-migration"); err != nil {
		t.Fatalf("forward migration: %v", err)
	}
}
