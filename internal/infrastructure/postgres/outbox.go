package postgres

import (
	"context"
	"fmt"
	"time"

	exec "github.com/D1sordxr/packages/postgres/executor"
	"github.com/google/uuid"

	domainOutbox "github.com/D1sordxr/arcane-chat-backend/internal/domain/outbox"
)

const OutboxNotifyChannel = "outbox_events"

type OutboxStore struct {
	executor exec.Executor
}

func NewOutboxStore(executor exec.Executor) *OutboxStore {
	return &OutboxStore{executor: executor}
}

func (s *OutboxStore) Save(ctx context.Context, outbox domainOutbox.Outbox) error {
	const op = "postgres.OutboxStore.Save"

	const query = `
		WITH inserted AS (
			INSERT INTO outbox (
				id,
				entity_name,
				status,
				payload
			) VALUES ($1, $2, $3, $4)
			RETURNING 1
		)
		SELECT pg_notify($5, '') FROM inserted`

	if _, err := s.executor.GetExecutor(ctx).Exec(
		ctx,
		query,
		outbox.OutboxID,
		outbox.EntityName,
		outbox.Status,
		outbox.Payload,
		OutboxNotifyChannel,
	); err != nil {
		return fmt.Errorf("%s: %w", op, err)
	}

	return nil
}

func (s *OutboxStore) ClaimPending(ctx context.Context, entityNames []domainOutbox.EntityName, limit int) ([]domainOutbox.Outbox, error) {
	const op = "postgres.OutboxStore.ClaimPending"

	if len(entityNames) == 0 {
		return nil, nil
	}

	tx, err := s.executor.GetTxExecutor(ctx)
	if err != nil {
		return nil, fmt.Errorf("%s: get transaction: %w", op, err)
	}

	names := make([]string, len(entityNames))
	for i, name := range entityNames {
		names[i] = string(name)
	}

	const query = `
		SELECT
			id,
			entity_name,
			status,
			payload
		FROM outbox
		WHERE entity_name = ANY($1) AND status = $2
		ORDER BY created_at ASC
		LIMIT $3
		FOR UPDATE SKIP LOCKED`

	rows, err := tx.Query(ctx, query, names, domainOutbox.StatusPending, limit)
	if err != nil {
		return nil, fmt.Errorf("%s: query outbox: %w", op, err)
	}
	defer rows.Close()

	var outboxes []domainOutbox.Outbox
	for rows.Next() {
		var record domainOutbox.Outbox
		if err = rows.Scan(
			&record.OutboxID,
			&record.EntityName,
			&record.Status,
			&record.Payload,
		); err != nil {
			return nil, fmt.Errorf("%s: scan outbox: %w", op, err)
		}
		outboxes = append(outboxes, record)
	}

	if err = rows.Err(); err != nil {
		return nil, fmt.Errorf("%s: rows error: %w", op, err)
	}

	return outboxes, nil
}

func (s *OutboxStore) MarkProcessed(ctx context.Context, ids []uuid.UUID) error {
	const op = "postgres.OutboxStore.MarkProcessed"

	if len(ids) == 0 {
		return nil
	}

	tx, err := s.executor.GetTxExecutor(ctx)
	if err != nil {
		return fmt.Errorf("%s: get transaction: %w", op, err)
	}

	const query = `
		UPDATE outbox
		SET status = $1, updated_at = NOW()
		WHERE id = ANY($2)`

	if _, err = tx.Exec(ctx, query, domainOutbox.StatusProcessed, ids); err != nil {
		return fmt.Errorf("%s: execute update: %w", op, err)
	}

	return nil
}

func (s *OutboxStore) DeleteProcessedOlderThan(ctx context.Context, cutoff time.Time, limit int) (int64, error) {
	const op = "postgres.OutboxStore.DeleteProcessedOlderThan"

	if limit <= 0 {
		return 0, nil
	}

	const query = `
		DELETE FROM outbox
		WHERE id IN (
			SELECT id
			FROM outbox
			WHERE status = $1 AND updated_at < $2
			ORDER BY updated_at ASC
			LIMIT $3
		)`

	tag, err := s.executor.GetExecutor(ctx).Exec(
		ctx,
		query,
		domainOutbox.StatusProcessed,
		cutoff,
		limit,
	)
	if err != nil {
		return 0, fmt.Errorf("%s: %w", op, err)
	}

	return tag.RowsAffected(), nil
}
