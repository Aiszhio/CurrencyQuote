package quote

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"
)

var (
	ErrInvalid     = errors.New("invalid input")
	ErrNotFound    = errors.New("operation not found")
	ErrConflict    = errors.New("idempotency key already used for another pair")
	ErrUnavailable = errors.New("storage temporarily unavailable; write outcome may be unknown")

	decimalPattern = regexp.MustCompile(`^(0|[1-9][0-9]{0,19})(\.[0-9]{1,18})?$`)
	keyPattern     = regexp.MustCompile(`^[!-~]{1,128}$`)
)

// Operation - неизменяемые идентификаторы и текущее состояние одной операции обновления
type Operation struct {
	ID        string
	Pair      string
	Status    string
	CreatedAt time.Time

	Price        string
	ProviderDate string
	UpdatedAt    *time.Time
	Failure      string
}

// Rate - точная цена поставщика с отдельной датой курса
type Rate struct {
	Price string
	Date  string
}

// Store - операции хранилища, необходимые сервису котировок и единственному воркеру
type Store interface {
	// Create - сохраняет новую заявку или возвращает исходную операцию по ключу
	Create(context.Context, string, string, string) (Operation, error)

	// ByID - читает состояние и результат отдельной операции
	ByID(context.Context, string) (Operation, error)

	// ByPair - читает последний успешно сохранённый результат пары
	ByPair(context.Context, string) (Operation, error)

	// NextPending - выбирает следующую ожидающую заявку
	NextPending(context.Context) (Operation, error)

	// Complete - атомарно сохраняет проверенный результат или ошибку операции
	Complete(context.Context, string, Rate, string) error
}

// Provider - внешний источник курсов, используемый воркером
type Provider interface {
	// Fetch - принимает проверенную пару и возвращает проверенные цену и дату курса
	Fetch(context.Context, string) (Rate, error)
}

// ValidatePair - проверяет принадлежность пары к шести поддерживаемым направлениям
func ValidatePair(pair string) error {
	parts := strings.Split(pair, "/")

	if len(parts) != 2 || parts[0] == parts[1] || !currency(parts[0]) || !currency(parts[1]) {
		return fmt.Errorf("%w: pair must contain distinct EUR, USD or MXN currencies, for example EUR/MXN", ErrInvalid)
	}

	return nil
}

// currency - проверяет принадлежность валюты к поддерживаемому набору
func currency(value string) bool {
	return value == "EUR" || value == "USD" || value == "MXN"
}

// ValidateKey - ограничивает длину клиентского ключа и запрещает пробелы и управляющие символы
func ValidateKey(key string) error {
	if key != "" && !keyPattern.MatchString(key) {
		return fmt.Errorf("%w: Idempotency-Key must contain 1 to 128 visible ASCII characters", ErrInvalid)
	}

	return nil
}

// ValidateRate - проверяет положительную цену, допустимые формат и точность, а также дату курса
func ValidateRate(rate Rate) error {
	if !decimalPattern.MatchString(rate.Price) || strings.Trim(rate.Price, "0.") == "" {
		return errors.New("provider returned a nonpositive or unsupported decimal rate")
	}

	if _, err := time.Parse(time.DateOnly, rate.Date); err != nil {
		return errors.New("provider returned an invalid observation date")
	}

	return nil
}
