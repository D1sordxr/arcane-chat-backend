package sendMessage

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/D1sordxr/arcane-chat-backend/internal/application/message/dto"
	"github.com/D1sordxr/arcane-chat-backend/internal/infrastructure/ws/chathub"
	"github.com/D1sordxr/arcane-chat-backend/internal/infrastructure/ws/chathub/consts"
	"github.com/D1sordxr/arcane-chat-backend/internal/infrastructure/ws/chathub/transport"
)

type broadcastUseCase interface {
	Execute(ctx context.Context, req dto.BroadcastWithPubRequest) error
}

type Handler struct {
	opType consts.OperationType
	uc     broadcastUseCase
}

func New(uc broadcastUseCase) *Handler {
	return &Handler{
		opType: consts.SendMessage,
		uc:     uc,
	}
}

func (h *Handler) Handle(ctx context.Context, body json.RawMessage) chathub.OperationResponse {
	var req dto.BroadcastWithPubRequest
	if err := json.Unmarshal(body, &req); err != nil {
		return chathub.ErrorResponse(h.opType.String(), fmt.Errorf("invalid body format: %w", err))
	}

	if err := h.uc.Execute(ctx, req); err != nil {
		return chathub.ErrorResponse(h.opType.String(), fmt.Errorf("send message error: %w", err))
	}

	return chathub.SuccessResponse(h.opType.String(), map[string]string{
		"message": "success",
	})
}

func (h *Handler) Register(handlerStore transport.HandlerStore) {
	handlerStore[h.opType] = h
}
