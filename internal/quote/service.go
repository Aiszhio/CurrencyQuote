package quote

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
)

// Service - проверяет запросы и сохраняет операции в надёжной очереди
type Service struct {
	store     Store
	wake      chan struct{}
	attempts  int
	delay     time.Duration
	dbTimeout time.Duration
}

// NewService - связывает бизнес-операции с хранилищем и общим каналом пробуждения
func NewService(
	store Store,
	wake chan struct{},
	attempts int,
	delay time.Duration,
	dbTimeout time.Duration,
) *Service {
	return &Service{
		store:     store,
		wake:      wake,
		attempts:  attempts,
		delay:     delay,
		dbTimeout: dbTimeout,
	}
}

// Update - сохраняет один идентификатор и ключ во всех внутренних повторах записи
func (s *Service) Update(ctx context.Context, pair, clientKey string) (Operation, error) {
	if err := ValidatePair(pair); err != nil {
		return Operation{}, err
	}

	if err := ValidateKey(clientKey); err != nil {
		return Operation{}, err
	}

	id := uuid.NewString()
	key := "internal:" + id

	if clientKey != "" {
		key = "client:" + clientKey
	}

	var last error

	for attempt := 0; attempt < s.attempts; attempt++ {
		callCtx, cancel := context.WithTimeout(ctx, s.dbTimeout)
		op, err := s.store.Create(callCtx, id, pair, key)
		cancel()

		if err == nil {
			Notify(s.wake)

			return op, nil
		}

		if errors.Is(err, ErrConflict) {
			return Operation{}, err
		}

		last = err

		if attempt+1 < s.attempts && !pause(ctx, s.delay) {
			break
		}
	}

	return Operation{}, fmt.Errorf("%w: create operation %s: %v", ErrUnavailable, id, last)
}

// ByID - возвращает операцию без изменения её исторического результата
func (s *Service) ByID(ctx context.Context, id string) (Operation, error) {
	if parsed, err := uuid.Parse(id); err != nil || parsed.String() != id {
		return Operation{}, fmt.Errorf("%w: id must be a canonical UUID", ErrInvalid)
	}

	callCtx, cancel := context.WithTimeout(ctx, s.dbTimeout)
	defer cancel()

	return s.store.ByID(callCtx, id)
}

// ByPair - возвращает последний успешно сохранённый результат пары
func (s *Service) ByPair(ctx context.Context, pair string) (Operation, error) {
	if err := ValidatePair(pair); err != nil {
		return Operation{}, err
	}

	callCtx, cancel := context.WithTimeout(ctx, s.dbTimeout)
	defer cancel()

	return s.store.ByPair(callCtx, pair)
}

// Notify - объединяет сигналы пробуждения без задержки HTTP-ответа
func Notify(wake chan struct{}) {
	select {
	case wake <- struct{}{}:
	default:
	}
}

// pause - ожидает повтор с освобождением таймера при отмене
func pause(ctx context.Context, delay time.Duration) bool {
	timer := time.NewTimer(delay)
	defer timer.Stop()

	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}
