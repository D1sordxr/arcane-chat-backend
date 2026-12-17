package outbox

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/google/uuid"

	"github.com/D1sordxr/arcane-chat-backend/internal/domain/core/shared/outbox/entity"
	"github.com/D1sordxr/arcane-chat-backend/internal/domain/core/shared/outbox/vo"
)

const defaultBatchSize = 100

type Store interface {
	ClaimPending(ctx context.Context, entityNames []vo.EntityName, limit int) ([]entity.Outbox, error)
	MarkProcessed(ctx context.Context, ids []uuid.UUID) error
}

type TxManager interface {
	WithTransaction(ctx context.Context, fn func(ctx context.Context) error) error
}

type Publisher interface {
	PublishBatch(ctx context.Context, records []entity.Outbox) ([]uuid.UUID, error)
}

type Processor struct {
	store       Store
	tx          TxManager
	publisher   Publisher
	entityNames []vo.EntityName
	batchSize   int
}

func NewProcessor(
	store Store,
	tx TxManager,
	publisher Publisher,
	entityNames []vo.EntityName,
	batchSize int,
) *Processor {
	if batchSize <= 0 {
		batchSize = defaultBatchSize
	}

	return &Processor{
		store:       store,
		tx:          tx,
		publisher:   publisher,
		entityNames: slices.Clone(entityNames),
		batchSize:   batchSize,
	}
}

func (p *Processor) ProcessBatch(ctx context.Context) (int, error) {
	var claimed int
	var published int
	var publishErr error

	txErr := p.tx.WithTransaction(ctx, func(txCtx context.Context) error {
		records, err := p.store.ClaimPending(txCtx, p.entityNames, p.batchSize)
		if err != nil {
			return fmt.Errorf("claim pending outbox: %w", err)
		}

		claimed = len(records)
		if claimed == 0 {
			return nil
		}

		ids, err := p.publisher.PublishBatch(txCtx, records)
		publishErr = err

		if len(ids) == 0 {
			if err != nil {
				return fmt.Errorf("publish outbox batch: %w", err)
			}

			return errors.New("publish outbox batch: no records published")
		}

		if err = p.store.MarkProcessed(txCtx, ids); err != nil {
			return fmt.Errorf("mark outbox processed: %w", err)
		}

		published = len(ids)

		return nil
	})
	if txErr != nil {
		if publishErr != nil && !errors.Is(txErr, publishErr) {
			return 0, fmt.Errorf("%w (publish error: %w)", txErr, publishErr)
		}

		return 0, txErr
	}

	if publishErr != nil {
		return published, fmt.Errorf("publish outbox batch partially failed (%d/%d): %w", published, claimed, publishErr)
	}

	return published, nil
}
