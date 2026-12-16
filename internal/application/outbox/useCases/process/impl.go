package process

import (
	"context"
	"errors"
	"fmt"

	"github.com/D1sordxr/arcane-chat-backend/internal/domain/core/shared/broker/entity"
	"github.com/D1sordxr/arcane-chat-backend/internal/domain/core/shared/outbox/filters"
	"github.com/D1sordxr/arcane-chat-backend/internal/domain/core/shared/outbox/ports"
	"github.com/D1sordxr/arcane-chat-backend/internal/domain/core/shared/outbox/vo"
	sharedPorts "github.com/D1sordxr/arcane-chat-backend/internal/domain/core/shared/ports"
)

type txManager interface {
	WithTransaction(ctx context.Context, fn func(ctx context.Context) error) error
}

type UseCase struct {
	txManager txManager
	store     ports.ProcessStore
	producer  sharedPorts.Producer
}

func NewUseCase(
	store ports.ProcessStore,
	txManager txManager,
	producer sharedPorts.Producer,
) *UseCase {
	return &UseCase{
		store:     store,
		txManager: txManager,
		producer:  producer,
	}
}

func (uc *UseCase) Process(ctx context.Context, filter filters.GetOutbox) error {
	var errs []error

	txErr := uc.txManager.WithTransaction(ctx, func(txCtx context.Context) error {
		messages, err := uc.store.GetMessagesForUpdate(txCtx, filter)
		if err != nil {
			return fmt.Errorf("get message error: %w", err)
		}

		for _, msg := range messages {
			if err = uc.producer.Publish(txCtx, entity.Message{
				Key:   []byte(msg.OutboxID.String()),
				Value: msg.Payload,
			}); err != nil {
				if updateErr := uc.store.UpdateStatus(txCtx, filters.SetOutboxStatus{
					OutboxID: msg.OutboxID,
					Status:   vo.StatusFailed,
				}); updateErr != nil {
					errs = append(errs, fmt.Errorf("mark failed (id=%s): %w", msg.OutboxID, updateErr))
				}
				errs = append(errs, fmt.Errorf("send (id=%s): %w", msg.OutboxID, err))
				continue
			}

			if err = uc.store.UpdateStatus(txCtx, filters.SetOutboxStatus{
				OutboxID: msg.OutboxID,
				Status:   vo.StatusProcessed,
			}); err != nil {
				errs = append(errs, fmt.Errorf("mark processed (id=%s): %w", msg.OutboxID, err))
			}
		}

		return nil
	})
	if txErr != nil {
		if len(errs) > 0 {
			return fmt.Errorf("tx error: %w: processed with errors: %w", txErr, errors.Join(errs...))
		}
		return fmt.Errorf("tx error: %w", txErr)
	}

	if len(errs) > 0 {
		return fmt.Errorf("processed with errors: %w", errors.Join(errs...))
	}

	return nil
}
