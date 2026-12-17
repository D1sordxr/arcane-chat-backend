package stream

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"

	domainOutbox "github.com/D1sordxr/arcane-chat-backend/internal/domain/outbox"
)

const (
	FieldID      = "id"
	FieldEntity  = "entity"
	FieldPayload = "payload"

	defaultMaxLen int64 = 10000
)

type OutboxPublisher struct {
	client redis.UniversalClient
	stream string
	maxLen int64
}

func NewOutboxPublisher(client redis.UniversalClient, stream string, maxLen int64) *OutboxPublisher {
	if maxLen <= 0 {
		maxLen = defaultMaxLen
	}

	return &OutboxPublisher{
		client: client,
		stream: stream,
		maxLen: maxLen,
	}
}

func (p *OutboxPublisher) PublishBatch(ctx context.Context, records []domainOutbox.Outbox) ([]uuid.UUID, error) {
	if len(records) == 0 {
		return nil, nil
	}

	pipe := p.client.Pipeline()
	cmds := make([]*redis.StringCmd, len(records))

	for i, rec := range records {
		cmds[i] = pipe.XAdd(ctx, &redis.XAddArgs{
			Stream: p.stream,
			MaxLen: p.maxLen,
			Approx: true,
			ID:     "*",
			Values: []any{
				FieldID, rec.OutboxID.String(),
				FieldEntity, string(rec.EntityName),
				FieldPayload, rec.Payload,
			},
		})
	}

	_, execErr := pipe.Exec(ctx)

	published := make([]uuid.UUID, 0, len(records))
	var firstErr error

	for i, cmd := range cmds {
		if err := cmd.Err(); err != nil {
			if firstErr == nil {
				firstErr = fmt.Errorf("xadd outbox %s: %w", records[i].OutboxID, err)
			}
			continue
		}
		if cmd.Val() == "" {
			if firstErr == nil {
				if execErr != nil {
					firstErr = fmt.Errorf("xadd outbox %s: %w", records[i].OutboxID, execErr)
				} else {
					firstErr = fmt.Errorf("xadd outbox %s: empty stream id", records[i].OutboxID)
				}
			}
			continue
		}
		published = append(published, records[i].OutboxID)
	}

	if len(published) == 0 && execErr != nil {
		return nil, fmt.Errorf("exec redis pipeline (%d records): %w", len(records), execErr)
	}

	if firstErr != nil {
		return published, firstErr
	}

	if execErr != nil {
		return published, fmt.Errorf("exec redis pipeline: %w", execErr)
	}

	return published, nil
}
