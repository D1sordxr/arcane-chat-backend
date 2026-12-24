package query

import (
	"context"

	"github.com/google/uuid"

	"github.com/D1sordxr/arcane-chat-backend/internal/application/message/port"
	domainChat "github.com/D1sordxr/arcane-chat-backend/internal/domain/chat"
	domainMessage "github.com/D1sordxr/arcane-chat-backend/internal/domain/message"
)

const (
	defaultLimit = 100
	maxLimit     = 500
)

type List struct {
	reader port.Reader
	chats  port.ChatValidator
}

func NewList(reader port.Reader, chats port.ChatValidator) *List {
	return &List{reader: reader, chats: chats}
}

type ListIn struct {
	CallerID uuid.UUID
	ChatID   uuid.UUID
	Limit    int
	Cursor   int64
}

type ListOut struct {
	Messages   []domainMessage.Preview
	NextCursor int64
	HasMore    bool
}

func (q *List) Handle(ctx context.Context, in ListIn) (ListOut, error) {
	isMember, err := q.chats.IsMember(ctx, in.ChatID, in.CallerID)
	if err != nil {
		return ListOut{}, err
	}

	if !isMember {
		return ListOut{}, domainChat.ErrAccessDenied
	}

	limit := in.Limit
	switch {
	case limit <= 0:
		limit = defaultLimit
	case limit > maxLimit:
		limit = maxLimit
	}

	messages, err := q.reader.List(ctx, domainMessage.ReadFilter{
		ChatID: in.ChatID,
		Limit:  limit + 1,
		Cursor: in.Cursor,
	})
	if err != nil {
		return ListOut{}, err
	}

	hasMore := len(messages) > limit
	if hasMore {
		messages = messages[:limit]
	}

	out := ListOut{Messages: messages, HasMore: hasMore}
	if len(messages) > 0 {
		out.NextCursor = messages[len(messages)-1].ID
	}

	return out, nil
}
