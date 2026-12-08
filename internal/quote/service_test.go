package quote

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"sync"
	"testing"
	"time"
)

// memoryStore - потокобезопасное тестовое хранилище с управляемыми ошибками записи
type memoryStore struct {
	mu               sync.Mutex
	ops              map[string]Operation
	keys             map[string]string
	queue            []string
	latest           map[string]string
	createFailures   int
	ambiguous        bool
	nextFailures     int
	completeFailures int
	completed        chan Operation
	createdIDs       []string
	createdKeys      []string
}

// newMemoryStore - создаёт изолированное управляемое состояние теста
func newMemoryStore() *memoryStore {
	return &memoryStore{
		ops:       map[string]Operation{},
		keys:      map[string]string{},
		latest:    map[string]string{},
		completed: make(chan Operation, 100),
	}
}

// Create - имитирует уникальность ключей и потерю подтверждения коммита
func (s *memoryStore) Create(_ context.Context, id, pair, key string) (Operation, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.createdIDs = append(s.createdIDs, id)
	s.createdKeys = append(s.createdKeys, key)

	if s.createFailures > 0 {
		s.createFailures--

		return Operation{}, errors.New("database unavailable")
	}

	if original, ok := s.keys[key]; ok {
		op := s.ops[original]

		if op.Pair != pair {
			return Operation{}, ErrConflict
		}

		return op, nil
	}

	op := Operation{
		ID:        id,
		Pair:      pair,
		Status:    "pending",
		CreatedAt: time.Now().UTC(),
	}

	s.keys[key] = id
	s.ops[id] = op
	s.queue = append(s.queue, id)

	if s.ambiguous {
		s.ambiguous = false

		return Operation{}, errors.New("connection lost after commit")
	}

	return op, nil
}

// ByID - возвращает копию операции под защитой мьютекса
func (s *memoryStore) ByID(_ context.Context, id string) (Operation, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if op, ok := s.ops[id]; ok {
		return op, nil
	}

	return Operation{}, ErrNotFound
}

// ByPair - возвращает последнюю успешную операцию тестового хранилища
func (s *memoryStore) ByPair(_ context.Context, pair string) (Operation, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if id, ok := s.latest[pair]; ok {
		return s.ops[id], nil
	}

	return Operation{}, ErrNotFound
}

// NextPending - имитирует временные ошибки чтения очереди
func (s *memoryStore) NextPending(_ context.Context) (Operation, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.nextFailures > 0 {
		s.nextFailures--

		return Operation{}, errors.New("temporary database outage")
	}

	for _, id := range s.queue {
		if s.ops[id].Status == "pending" {
			return s.ops[id], nil
		}
	}

	return Operation{}, ErrNotFound
}

// Complete - атомарно сохраняет тестовый результат и уведомляет ожидающий тест
func (s *memoryStore) Complete(_ context.Context, id string, rate Rate, failure string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.completeFailures > 0 {
		s.completeFailures--

		return errors.New("save unavailable")
	}

	op := s.ops[id]
	if op.Status != "pending" {
		return nil
	}

	if failure != "" {
		op.Status = "failed"
		op.Failure = failure
	} else {
		now := time.Now().UTC()

		op.Status = "succeeded"
		op.Price = rate.Price
		op.ProviderDate = rate.Date
		op.UpdatedAt = &now

		s.latest[op.Pair] = id
	}

	s.ops[id] = op
	s.completed <- op

	return nil
}

// controlledProvider - управляет ответом через каналы для проверки pending без задержек ожидания
type controlledProvider struct {
	started chan string
	release chan error
}

// Fetch - сообщает об активном запросе и ожидает решения теста либо отмены
func (p *controlledProvider) Fetch(ctx context.Context, pair string) (Rate, error) {
	select {
	case p.started <- pair:
	case <-ctx.Done():
		return Rate{}, ctx.Err()
	}

	select {
	case err := <-p.release:
		return Rate{Price: "20.123456789012345678", Date: "2026-01-02"}, err
	case <-ctx.Done():
		return Rate{}, ctx.Err()
	}
}

// observer - принимает метрики в тестах бизнес-операций
type observer struct{}

// Attempt - реализует интерфейс метрик тестового воркера
func (observer) Attempt(string) {}

// Finished - реализует интерфейс метрик тестового воркера
func (observer) Finished(string, time.Duration) {}

// DatabaseRetry - реализует интерфейс метрик тестового воркера
func (observer) DatabaseRetry() {}

// startWorker - запускает отменяемый воркер и ожидает завершения его горутины при очистке
func startWorker(
	t *testing.T,
	s *memoryStore,
	p *controlledProvider,
	wake chan struct{},
) context.CancelFunc {
	t.Helper()

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	w := NewWorker(
		s,
		p,
		wake,
		log,
		observer{},
		time.Second,
		time.Second,
		time.Millisecond,
		1,
	)

	go func() {
		defer close(done)

		w.Run(ctx)
	}()

	t.Cleanup(func() {
		cancel()

		select {
		case <-done:
		case <-time.After(2 * time.Second):
			t.Error("worker did not stop")
		}
	})

	return cancel
}

// receive - ожидает событие синхронизации с ограничением времени для обнаружения зависаний
func receive[T any](t *testing.T, ch <-chan T) T {
	t.Helper()

	select {
	case value := <-ch:
		return value
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for test event")

		var zero T

		return zero
	}
}

// TestWorkerHistory - проверяет переходы состояний, доступность прежнего успеха и повтор ошибки
func TestWorkerHistory(t *testing.T) {
	s := newMemoryStore()
	wake := make(chan struct{}, 1)
	service := NewService(s, wake, 3, time.Millisecond, time.Second)
	p := &controlledProvider{started: make(chan string), release: make(chan error)}
	startWorker(t, s, p, wake)

	first, err := service.Update(context.Background(), "EUR/MXN", "first")
	if err != nil {
		t.Fatal(err)
	}

	receive(t, p.started)
	if op, _ := service.ByID(context.Background(), first.ID); op.Status != "pending" {
		t.Fatalf("state: %+v", op)
	}

	if _, err := service.ByPair(context.Background(), "EUR/MXN"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("before success: %v", err)
	}

	p.release <- nil
	old := receive(t, s.completed)

	second, err := service.Update(context.Background(), "EUR/MXN", "second")
	if err != nil {
		t.Fatal(err)
	}

	receive(t, p.started)
	if latest, _ := service.ByPair(context.Background(), "EUR/MXN"); latest.ID != first.ID {
		t.Fatal("pending hid the previous result")
	}

	p.release <- errors.New("upstream unavailable")
	failed := receive(t, s.completed)
	if failed.ID != second.ID || failed.Status != "failed" || failed.Failure == "" {
		t.Fatalf("failed: %+v", failed)
	}

	if latest, _ := service.ByPair(context.Background(), "EUR/MXN"); latest.ID != first.ID {
		t.Fatal("failure hid previous success")
	}

	replay, err := service.Update(context.Background(), "EUR/MXN", "second")
	if err != nil || replay.ID != second.ID || replay.Status != "failed" {
		t.Fatalf("failed replay: %+v %v", replay, err)
	}

	third, err := service.Update(context.Background(), "EUR/MXN", "third")
	if err != nil {
		t.Fatal(err)
	}

	receive(t, p.started)
	p.release <- nil
	receive(t, s.completed)
	if latest, _ := service.ByPair(context.Background(), "EUR/MXN"); latest.ID != third.ID {
		t.Fatal("new success was not published")
	}

	unchanged, _ := service.ByID(context.Background(), first.ID)
	if unchanged.Price != old.Price || !unchanged.UpdatedAt.Equal(*old.UpdatedAt) {
		t.Fatal("history was overwritten")
	}
}

// TestConcurrentIdempotency - проверяет общий ID при конкурентных повторах и независимость запросов без ключа
func TestConcurrentIdempotency(t *testing.T) {
	s := newMemoryStore()
	service := NewService(s, make(chan struct{}, 1), 3, time.Millisecond, time.Second)
	results := make(chan Operation, 32)
	errorsCh := make(chan error, 32)
	var group sync.WaitGroup

	for i := 0; i < 32; i++ {
		group.Add(1)

		go func() {
			defer group.Done()

			op, err := service.Update(context.Background(), "EUR/USD", "same")
			results <- op
			errorsCh <- err
		}()
	}

	group.Wait()
	close(results)
	close(errorsCh)

	for err := range errorsCh {
		if err != nil {
			t.Fatal(err)
		}
	}

	id := ""

	for op := range results {
		if id == "" {
			id = op.ID
		}

		if id != op.ID {
			t.Fatal("duplicate operation")
		}
	}

	if _, err := service.Update(context.Background(), "USD/EUR", "same"); !errors.Is(err, ErrConflict) {
		t.Fatalf("conflict: %v", err)
	}

	a, _ := service.Update(context.Background(), "EUR/USD", "")
	b, _ := service.Update(context.Background(), "EUR/USD", "")
	if a.ID == b.ID {
		t.Fatal("unkeyed calls shared an identity")
	}
}

// TestAmbiguousCreate - проверяет сохранение UUID и ключа после ошибки с неопределённым исходом записи
func TestAmbiguousCreate(t *testing.T) {
	for _, ambiguous := range []bool{false, true} {
		t.Run(fmt.Sprint(ambiguous), func(t *testing.T) {
			s := newMemoryStore()
			s.ambiguous = ambiguous
			if !ambiguous {
				s.createFailures = 1
			}

			wake := make(chan struct{}, 1)
			service := NewService(s, wake, 2, time.Millisecond, time.Second)
			op, err := service.Update(context.Background(), "EUR/USD", "")
			if err != nil || op.ID == "" {
				t.Fatalf("update: %+v %v", op, err)
			}

			if len(s.createdIDs) != 2 || s.createdIDs[0] != s.createdIDs[1] || s.createdKeys[0] != s.createdKeys[1] {
				t.Fatal("retry changed identity")
			}

			if len(s.ops) != 1 || len(wake) != 1 {
				t.Fatal("expected one saved operation and one wake")
			}
		})
	}

	s := newMemoryStore()
	s.ambiguous = true
	wake := make(chan struct{}, 1)
	service := NewService(s, wake, 1, time.Millisecond, time.Second)
	if _, err := service.Update(context.Background(), "EUR/USD", "unknown"); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("exhaustion: %v", err)
	}

	if len(wake) != 0 || len(s.ops) != 1 {
		t.Fatal("uncertain writes must not emit a confirmed-save notification")
	}

	if _, err := service.Update(context.Background(), "EUR/USD", "unknown"); err != nil {
		t.Fatal(err)
	}
}

// TestStartupRecoveryAndDatabaseRetry - проверяет обработку сохранённой очереди при временных ошибках чтения и записи
func TestStartupRecoveryAndDatabaseRetry(t *testing.T) {
	s := newMemoryStore()
	op, _ := s.Create(context.Background(), "startup-id", "EUR/MXN", "key")
	s.nextFailures = 2
	s.completeFailures = 2
	p := &controlledProvider{started: make(chan string), release: make(chan error)}
	startWorker(t, s, p, make(chan struct{}, 1))
	receive(t, p.started)
	p.release <- nil
	if completed := receive(t, s.completed); completed.ID != op.ID || completed.Status != "succeeded" {
		t.Fatalf("recovery: %+v", completed)
	}

	select {
	case <-p.started:
		t.Fatal("provider refetched after a save failure")
	default:
	}
}

// TestStopDuringFetch - проверяет сохранение pending при остановке и восстановление новым воркером
func TestStopDuringFetch(t *testing.T) {
	s := newMemoryStore()
	op, _ := s.Create(context.Background(), "restart-id", "EUR/USD", "key")
	p := &controlledProvider{started: make(chan string), release: make(chan error)}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	w := NewWorker(
		s,
		p,
		make(chan struct{}, 1),
		log,
		observer{},
		time.Second,
		time.Second,
		time.Millisecond,
		1,
	)

	go func() {
		defer close(done)

		w.Run(ctx)
	}()

	receive(t, p.started)
	cancel()
	receive(t, done)
	if pending, _ := s.ByID(context.Background(), op.ID); pending.Status != "pending" {
		t.Fatalf("shutdown lost work: %+v", pending)
	}

	startWorker(t, s, p, make(chan struct{}, 1))
	receive(t, p.started)
	p.release <- nil
	if completed := receive(t, s.completed); completed.ID != op.ID {
		t.Fatal("wrong recovered operation")
	}
}

// TestValidation - проверяет отклонение неподдерживаемых пар, неверных ключей и неточных цен
func TestValidation(t *testing.T) {
	for _, pair := range []string{"EUR/EUR", "eur/USD", "GBP/USD", "EUR", "EUR/USD/MXN", " EUR/USD"} {
		if ValidatePair(pair) == nil {
			t.Errorf("accepted %q", pair)
		}
	}

	for _, pair := range []string{"EUR/USD", "EUR/MXN", "USD/EUR", "USD/MXN", "MXN/EUR", "MXN/USD"} {
		if err := ValidatePair(pair); err != nil {
			t.Error(err)
		}
	}

	for _, key := range []string{"with space", "\n", "ключ"} {
		if ValidateKey(key) == nil {
			t.Errorf("accepted key %q", key)
		}
	}

	for _, price := range []string{"0", "-1", "1e-5", "NaN", "0.0000000000000000001", "100000000000000000000"} {
		if ValidateRate(Rate{price, "2026-01-02"}) == nil {
			t.Errorf("accepted price %q", price)
		}
	}
}

// TestCoalescedWakeDrainsQueue - проверяет обработку накопленных заявок по одному сигналу пробуждения
func TestCoalescedWakeDrainsQueue(t *testing.T) {
	s := newMemoryStore()
	wake := make(chan struct{}, 1)
	service := NewService(s, wake, 1, time.Millisecond, time.Second)

	const count = 16

	for i := 0; i < count; i++ {
		if _, err := service.Update(context.Background(), "USD/MXN", fmt.Sprintf("key-%d", i)); err != nil {
			t.Fatal(err)
		}
	}

	if len(wake) != 1 {
		t.Fatal("wakeups did not coalesce")
	}

	p := &controlledProvider{started: make(chan string), release: make(chan error)}
	startWorker(t, s, p, wake)

	for i := 0; i < count; i++ {
		receive(t, p.started)
		p.release <- nil
		if op := receive(t, s.completed); op.Status != "succeeded" {
			t.Fatalf("operation did not finish: %+v", op)
		}
	}
}
