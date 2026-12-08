package postgres

import (
	"context"
	"errors"
	"fmt"

	"currencyquote/internal/quote"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

const columns = `
	id::text,
	pair,
	status,
	created_at,
	COALESCE(price::text, ''),
	COALESCE(to_char(provider_date, 'YYYY-MM-DD'), ''),
	updated_at,
	COALESCE(failure, '')
`

// Store - адаптер PostgreSQL с пулом, принадлежащим приложению
type Store struct {
	pool *pgxpool.Pool
}

// New - принимает настроенный и подключённый пул соединений
func New(pool *pgxpool.Pool) *Store {
	return &Store{pool: pool}
}

// scan - читает общие поля операции и преобразует отсутствие строки в бизнес-ошибку
func scan(row pgx.Row) (quote.Operation, error) {
	var op quote.Operation

	err := row.Scan(
		&op.ID,
		&op.Pair,
		&op.Status,
		&op.CreatedAt,
		&op.Price,
		&op.ProviderDate,
		&op.UpdatedAt,
		&op.Failure,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return op, quote.ErrNotFound
	}

	if err != nil {
		return op, fmt.Errorf("scan operation: %w", err)
	}

	return op, nil
}

// Create - разрешает конкуренцию ключей средствами PostgreSQL без изменения исходной операции
func (s *Store) Create(ctx context.Context, id, pair, key string) (quote.Operation, error) {
	const insertQuery = `
		INSERT INTO quote_operations (id, pair, idempotency_key)
		VALUES ($1, $2, $3)
		ON CONFLICT (idempotency_key) DO NOTHING
		RETURNING ` + columns

	row := s.pool.QueryRow(ctx, insertQuery, id, pair, key)
	op, err := scan(row)
	if errors.Is(err, quote.ErrNotFound) {
		// Отдельный запрос READ COMMITTED видит запись победителя после ожидания конфликтующей вставки
		const selectQuery = `
			SELECT ` + columns + `
			FROM quote_operations
			WHERE idempotency_key = $1
		`

		row = s.pool.QueryRow(ctx, selectQuery, key)
		op, err = scan(row)
	}

	if err != nil {
		return quote.Operation{}, fmt.Errorf("create or recover operation: %w", err)
	}

	if op.Pair != pair {
		return quote.Operation{}, quote.ErrConflict
	}

	return op, nil
}

// ByID - читает операцию с закреплённым за ней терминальным результатом
func (s *Store) ByID(ctx context.Context, id string) (quote.Operation, error) {
	const query = `
		SELECT ` + columns + `
		FROM quote_operations
		WHERE id = $1
	`

	return scan(s.pool.QueryRow(ctx, query, id))
}

// ByPair - выбирает последний успех по порядку сохранений, независимо от дат и часов
func (s *Store) ByPair(ctx context.Context, pair string) (quote.Operation, error) {
	const query = `
		SELECT ` + columns + `
		FROM quote_operations
		WHERE pair = $1 AND status = 'succeeded'
		ORDER BY success_order DESC
		LIMIT 1
	`

	return scan(s.pool.QueryRow(ctx, query, pair))
}

// NextPending - выбирает самую раннюю заявку для единственного воркера
func (s *Store) NextPending(ctx context.Context) (quote.Operation, error) {
	const query = `
		SELECT ` + columns + `
		FROM quote_operations
		WHERE status = 'pending'
		ORDER BY queue_order
		LIMIT 1
	`

	return scan(s.pool.QueryRow(ctx, query))
}

// Complete - атомарно сохраняет терминальное состояние с безопасным повтором после потери подтверждения
func (s *Store) Complete(ctx context.Context, id string, rate quote.Rate, failure string) error {
	var count int64

	if failure == "" {
		const query = `
			UPDATE quote_operations
			SET status = 'succeeded',
				price = $2,
				provider_date = $3,
				updated_at = clock_timestamp(),
				success_order = nextval('quote_success_order')
			WHERE id = $1 AND status = 'pending'
		`

		tag, err := s.pool.Exec(ctx, query, id, rate.Price, rate.Date)
		if err != nil {
			return fmt.Errorf("persist terminal operation: %w", err)
		}

		count = tag.RowsAffected()
	} else {
		const query = `
			UPDATE quote_operations
			SET status = 'failed', failure = $2
			WHERE id = $1 AND status = 'pending'
		`

		tag, err := s.pool.Exec(ctx, query, id, failure)
		if err != nil {
			return fmt.Errorf("persist terminal operation: %w", err)
		}

		count = tag.RowsAffected()
	}

	if count == 1 {
		return nil
	}

	op, err := s.ByID(ctx, id)
	if err != nil {
		return fmt.Errorf("confirm terminal operation: %w", err)
	}

	if op.Status == "pending" {
		return errors.New("operation is unexpectedly still pending")
	}

	// При единственном воркере терминальная строка подтверждает успех его предыдущей попытки записи
	return nil
}
