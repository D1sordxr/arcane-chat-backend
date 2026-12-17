package ws

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"

	outboxVO "github.com/D1sordxr/arcane-chat-backend/internal/domain/core/shared/outbox/vo"
	"github.com/D1sordxr/arcane-chat-backend/internal/infrastructure/redis/stream"
	"github.com/D1sordxr/arcane-chat-backend/internal/infrastructure/ws/chathub"
)

type Broadcaster interface {
	Broadcast(chatID string, payload []byte)
}

type FanoutHandler struct {
	log         *slog.Logger
	broadcaster Broadcaster
}

func NewFanoutHandler(log *slog.Logger, broadcaster Broadcaster) *FanoutHandler {
	return &FanoutHandler{
		log:         log,
		broadcaster: broadcaster,
	}
}

func (f *FanoutHandler) HandleEvent(_ context.Context, event stream.Event) error {
	switch event.Entity {
	case string(outboxVO.MessageEntity):
		var msg chathub.Message
		if err := json.Unmarshal(event.Payload, &msg); err != nil {
			return fmt.Errorf("unmarshal message payload: %w", err)
		}
		if msg.ChatID == "" {
			return fmt.Errorf("message payload missing chat_id")
		}

		frame, err := json.Marshal(chathub.SuccessResponse(0, chathub.OpBroadcast, msg))
		if err != nil {
			return fmt.Errorf("marshal broadcast frame: %w", err)
		}

		f.broadcaster.Broadcast(msg.ChatID, frame)
		return nil
	default:
		f.log.Debug("Ignoring unknown stream event entity",
			"entity", event.Entity,
			"stream_id", event.StreamID,
		)
		return nil
	}
}
