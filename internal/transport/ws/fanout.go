package ws

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"

	domainOutbox "github.com/D1sordxr/arcane-chat-backend/internal/domain/outbox"
	"github.com/D1sordxr/arcane-chat-backend/internal/infrastructure/redis/stream"
	"github.com/D1sordxr/arcane-chat-backend/internal/infrastructure/ws/chathub"
)

type FanoutTarget interface {
	Broadcast(chatID string, payload []byte)
	SubscribeUser(userID, chatID string)
}

type FanoutHandler struct {
	log    *slog.Logger
	target FanoutTarget
}

func NewFanoutHandler(log *slog.Logger, target FanoutTarget) *FanoutHandler {
	return &FanoutHandler{
		log:    log,
		target: target,
	}
}

func (f *FanoutHandler) HandleEvent(_ context.Context, event stream.Event) error {
	switch event.Entity {
	case string(domainOutbox.EntityMessage):
		var msg chathub.Message
		if err := json.Unmarshal(event.Payload, &msg); err != nil {
			return fmt.Errorf("unmarshal message payload: %w", err)
		}
		if msg.ChatID == "" {
			return errors.New("message payload missing chat_id")
		}

		frame, err := json.Marshal(chathub.SuccessResponse(0, chathub.OpBroadcast, msg))
		if err != nil {
			return fmt.Errorf("marshal broadcast frame: %w", err)
		}

		f.target.Broadcast(msg.ChatID, frame)
		return nil
	case string(domainOutbox.EntityChatMemberAdded):
		var ev chathub.MemberAddedEvent
		if err := json.Unmarshal(event.Payload, &ev); err != nil {
			return fmt.Errorf("unmarshal chat member added payload: %w", err)
		}
		if ev.ChatID == "" || ev.UserID == "" {
			return errors.New("chat member added payload missing chat_id or user_id")
		}

		f.target.SubscribeUser(ev.UserID, ev.ChatID)
		return nil
	default:
		f.log.Debug("Ignoring unknown stream event entity",
			"entity", event.Entity,
			"stream_id", event.StreamID,
		)
		return nil
	}
}
