package repositories

import (
	"context"

	exec "github.com/D1sordxr/packages/postgres/executor"

	"github.com/D1sordxr/arcane-chat-backend/internal/domain/core/shared/outbox/entity"
)

type OutboxRepo struct {
	q exec.Querier
}

func NewOutboxRepo(q exec.Querier) *OutboxRepo {
	return &OutboxRepo{q: q}
}

func (r *OutboxRepo) Save(ctx context.Context, outbox entity.Outbox) error {
	executor := r.q.GetExecutor(ctx)
	query := `
		INSERT INTO outbox (
			id,
			entity_name,
			status,
			payload
		) VALUES ($1, $2, $3, $4)`

	if _, err := executor.Exec(
		ctx,
		query,
		outbox.OutboxID,
		outbox.EntityName,
		outbox.Status,
		outbox.Payload,
	); err != nil {
		return err
	}

	return nil
}
