package ws

import (
	"context"
	"net/http"

	"github.com/D1sordxr/arcane-chat-backend/internal/infrastructure/ws/chathub"
)

type Upgrader interface {
	HandleWebSocket(
		ctx context.Context,
		w http.ResponseWriter,
		r *http.Request,
		header http.Header,
		userID string,
		chatIDs ...string,
	) error
}

type MessageBroadcaster interface {
	Broadcast(ctx context.Context, message chathub.Message) error
}
