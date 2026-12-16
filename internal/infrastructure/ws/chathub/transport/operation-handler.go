package transport

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"

	"github.com/D1sordxr/arcane-chat-backend/internal/infrastructure/ws/chathub"
	"github.com/D1sordxr/arcane-chat-backend/internal/infrastructure/ws/chathub/consts"
	"github.com/D1sordxr/arcane-chat-backend/internal/infrastructure/ws/chathub/errors"
)

type (
	Handler interface {
		Handle(ctx context.Context, body json.RawMessage) chathub.OperationResponse
		Register(handlerStore HandlerStore)
	}
	HandlerStore     map[consts.OperationType]Handler
	OperationHandler struct {
		log          *slog.Logger
		handlerStore HandlerStore
	}
)

func NewOperationHandler(
	log *slog.Logger,
	handlers ...Handler,
) *OperationHandler {
	validHandlers := make(map[consts.OperationType]Handler, len(handlers))

	for _, h := range handlers {
		h.Register(validHandlers)
	}

	return &OperationHandler{
		log:          log,
		handlerStore: validHandlers,
	}
}

func (o *OperationHandler) Handle(
	ctx context.Context,
	data []byte,
) chathub.OperationResponse {
	const op = "ws.chathub.OperationHandler"

	var opDTO OperationHeader
	if err := json.Unmarshal(data, &opDTO); err != nil {
		return chathub.ErrorResponse(func() string {
			if opDTO.Operation != "" {
				return opDTO.Operation
			}
			return "unknown"
		}(), fmt.Errorf("%s: %w", op, errors.ErrInvalidOpFormat))
	}

	handler, exists := o.handlerStore[consts.OperationType(opDTO.Operation)]
	if !exists {
		return chathub.ErrorResponse(opDTO.Operation,
			fmt.Errorf("%s: %w", op, errors.ErrInvalidOpFormat),
		)
	}

	return handler.Handle(ctx, opDTO.Body)
}
