package postgres

import (
	"context"
	"fmt"

	exec "github.com/D1sordxr/packages/postgres/executor"
	"github.com/google/uuid"

	"github.com/D1sordxr/arcane-chat-backend/internal/domain/core/shared/outbox/entity"
	"github.com/D1sordxr/arcane-chat-backend/internal/domain/core/shared/outbox/vo"
)

type OutboxStore struct {
	executor exec.Executor
}

func NewOutboxStore(executor exec.Executor) *OutboxStore {
	return &OutboxStore{executor: executor}
}

func (s *OutboxStore) Save(ctx context.Context, outbox entity.Outbox) error {
	const op = "postgres.OutboxStore.Save"

	const query = `
		INSERT INTO outbox (
			id,
			entity_name,
			status,
			payload
		) VALUES ($1, $2, $3, $4)`

	if _, err := s.executor.GetExecutor(ctx).Exec(
		ctx,
		query,
		outbox.OutboxID,
		outbox.EntityName,
		outbox.Status,
		outbox.Payload,
	); err != nil {
		return fmt.Errorf("%s: %w", op, err)
	}

	return nil
}

func (s *OutboxStore) ClaimPending(ctx context.Context, entityNames []vo.EntityName, limit int) ([]entity.Outbox, error) {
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

	rows, err := tx.Query(ctx, query, names, vo.StatusPending, limit)
	if err != nil {
		return nil, fmt.Errorf("%s: query outbox: %w", op, err)
	}
	defer rows.Close()

	var outboxes []entity.Outbox
	for rows.Next() {
		var record entity.Outbox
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

	if _, err = tx.Exec(ctx, query, vo.StatusProcessed, ids); err != nil {
		return fmt.Errorf("%s: execute update: %w", op, err)
	}

	return nil
}
