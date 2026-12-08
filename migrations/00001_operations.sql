-- +goose Up
CREATE SEQUENCE quote_success_order;

CREATE TABLE quote_operations (
    id uuid PRIMARY KEY,
    queue_order bigint GENERATED ALWAYS AS IDENTITY,
    idempotency_key text NOT NULL UNIQUE,
    pair text NOT NULL,
    status text NOT NULL DEFAULT 'pending',
    created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    price numeric(38,18),
    provider_date date,
    updated_at timestamptz,
    success_order bigint,
    failure text
);

CREATE INDEX quote_pending_queue
    ON quote_operations (queue_order)
    WHERE status = 'pending';

CREATE INDEX quote_latest_success
    ON quote_operations (pair, success_order DESC)
    WHERE status = 'succeeded';

-- +goose Down
DROP TABLE quote_operations;
DROP SEQUENCE quote_success_order;
