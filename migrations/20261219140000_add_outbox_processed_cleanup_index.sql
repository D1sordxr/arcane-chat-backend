-- +goose Up

CREATE INDEX IF NOT EXISTS idx_outbox_processed_updated_at
    ON outbox (updated_at)
    WHERE status = 'processed';

-- +goose Down

DROP INDEX IF EXISTS idx_outbox_processed_updated_at;
