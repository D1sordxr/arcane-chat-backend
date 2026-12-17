-- +goose Up

ALTER TABLE messages
    ADD COLUMN idempotency_key UUID;

CREATE UNIQUE INDEX idx_messages_user_id_idempotency_key
    ON messages (user_id, idempotency_key)
    WHERE idempotency_key IS NOT NULL;

-- +goose Down

DROP INDEX IF EXISTS idx_messages_user_id_idempotency_key;

ALTER TABLE messages
    DROP COLUMN IF EXISTS idempotency_key;
