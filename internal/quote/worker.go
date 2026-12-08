package quote

import (
	"context"
	"errors"
	"log/slog"
	"time"
)

// Observer - интерфейс метрик воркера с ограниченными наборами исходов
type Observer interface {
	// Attempt - учитывает результат одной попытки получения курса
	Attempt(string)

	// Finished - учитывает подтверждённый результат и длительность обработки
	Finished(string, time.Duration)

	// DatabaseRetry - учитывает повтор обращения воркера к базе данных
	DatabaseRetry()
}

// Worker - последовательно обрабатывает сохранённые заявки при запуске и пробуждении
type Worker struct {
	store            Store
	provider         Provider
	wake             <-chan struct{}
	log              *slog.Logger
	observer         Observer
	dbTimeout        time.Duration
	providerTimeout  time.Duration
	delay            time.Duration
	providerAttempts int
}

// NewWorker - создаёт единственный фоновый обработчик приложения
func NewWorker(
	store Store,
	provider Provider,
	wake <-chan struct{},
	log *slog.Logger,
	observer Observer,
	dbTimeout time.Duration,
	providerTimeout time.Duration,
	delay time.Duration,
	providerAttempts int,
) *Worker {
	return &Worker{
		store:            store,
		provider:         provider,
		wake:             wake,
		log:              log,
		observer:         observer,
		dbTimeout:        dbTimeout,
		providerTimeout:  providerTimeout,
		delay:            delay,
		providerAttempts: providerAttempts,
	}
}

// Run - подхватывает pending при запуске и повторяет обращения к БД до отмены
func (w *Worker) Run(ctx context.Context) {
	for {
		if ctx.Err() != nil {
			return
		}

		callCtx, cancel := context.WithTimeout(ctx, w.dbTimeout)
		op, err := w.store.NextPending(callCtx)
		cancel()

		if errors.Is(err, ErrNotFound) {
			select {
			case <-ctx.Done():
				return
			case <-w.wake:
			}

			continue
		}

		if err != nil {
			w.retry(ctx, "read pending queue", "", err)

			continue
		}

		w.process(ctx, op)
	}
}

// process - получает курс вне транзакции и сохраняет один результат при повторах записи
func (w *Worker) process(ctx context.Context, op Operation) {
	started := time.Now()
	w.log.Info("processing operation", "operation_id", op.ID, "pair", op.Pair)

	rate, fetchErr := w.fetchRate(ctx, op.Pair)

	// При отмене оставляем заявку pending, чтобы восстановить её после перезапуска
	if ctx.Err() != nil {
		return
	}

	failure := ""
	outcome := "succeeded"

	if fetchErr != nil {
		failure = "exchange rate provider could not supply a valid quote"

		if errors.Is(fetchErr, context.DeadlineExceeded) {
			failure = "exchange rate provider request timed out"
		}

		outcome = "failed"
		w.log.Warn("provider failed", "operation_id", op.ID, "pair", op.Pair, "error", fetchErr)
	}

	if !w.saveResult(ctx, op.ID, rate, failure) {
		return
	}

	w.observer.Finished(outcome, time.Since(started))
	w.log.Info("operation finished", "operation_id", op.ID, "pair", op.Pair, "status", outcome)
}

// fetchRate - получает проверенный поставщиком курс с ограниченным числом попыток
func (w *Worker) fetchRate(ctx context.Context, pair string) (Rate, error) {
	var rate Rate
	var fetchErr error

	for attempt := 0; attempt < w.providerAttempts; attempt++ {
		if ctx.Err() != nil {
			return rate, ctx.Err()
		}

		callCtx, cancel := context.WithTimeout(ctx, w.providerTimeout)
		rate, fetchErr = w.provider.Fetch(callCtx, pair)
		cancel()

		outcome := "succeeded"
		if fetchErr != nil {
			outcome = "failed"
		}

		w.observer.Attempt(outcome)

		if fetchErr == nil {
			return rate, nil
		}

		if attempt+1 < w.providerAttempts && !pause(ctx, w.delay) {
			return rate, ctx.Err()
		}
	}

	return rate, fetchErr
}

// saveResult - повторяет запись полученного результата до подтверждения или отмены
func (w *Worker) saveResult(ctx context.Context, id string, rate Rate, failure string) bool {
	for ctx.Err() == nil {
		callCtx, cancel := context.WithTimeout(ctx, w.dbTimeout)
		err := w.store.Complete(callCtx, id, rate, failure)
		cancel()

		if err == nil {
			return true
		}

		w.retry(ctx, "save operation result", id, err)
	}

	return false
}

// retry - логирует ошибку БД и делает паузу с учётом отмены контекста
func (w *Worker) retry(ctx context.Context, action, id string, err error) {
	if ctx.Err() != nil {
		return
	}

	w.observer.DatabaseRetry()
	w.log.Warn(action, "operation_id", id, "error", err)
	pause(ctx, w.delay)
}
