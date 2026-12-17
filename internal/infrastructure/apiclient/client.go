package apiclient

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"google.golang.org/grpc"
	"google.golang.org/grpc/metadata"

	v1 "github.com/D1sordxr/arcane-chat-contracts/gen/go/arcanechat/v1"

	"github.com/D1sordxr/arcane-chat-backend/internal/infrastructure/ws/chathub"
)

const (
	authorizationKey = "authorization"
	bearerPrefix     = "Bearer "
)

type Client struct {
	users    v1.UserServiceClient
	messages v1.MessageServiceClient
}

func New(conn grpc.ClientConnInterface) *Client {
	return NewWithClients(
		v1.NewUserServiceClient(conn),
		v1.NewMessageServiceClient(conn),
	)
}

func NewWithClients(users v1.UserServiceClient, messages v1.MessageServiceClient) *Client {
	return &Client{
		users:    users,
		messages: messages,
	}
}

func (c *Client) ListUserChatIDs(ctx context.Context, token string, userID uuid.UUID) ([]string, error) {
	authCtx := withAuth(ctx, token)
	resp, err := c.users.ListUserChatIds(authCtx, &v1.ListUserChatIdsRequest{
		UserId: userID.String(),
	})
	if err != nil {
		return nil, fmt.Errorf("list user chat ids: %w", err)
	}

	return resp.GetChatIds(), nil
}

func (c *Client) SendMessage(
	ctx context.Context,
	token string,
	chatID string,
	content string,
	idempotencyKey string,
) (chathub.Message, error) {
	if idempotencyKey == "" {
		idempotencyKey = uuid.NewString()
	}

	authCtx := withAuth(ctx, token)
	resp, err := c.messages.SendMessage(authCtx, &v1.SendMessageRequest{
		ChatId:         chatID,
		Content:        content,
		IdempotencyKey: idempotencyKey,
	})
	if err != nil {
		return chathub.Message{}, fmt.Errorf("send message: %w", err)
	}

	msg := resp.GetMessage()
	if msg == nil {
		return chathub.Message{}, errors.New("send message: empty response message")
	}

	out := chathub.Message{
		ID:        msg.GetMessageId(),
		UserID:    msg.GetSenderId(),
		ChatID:    msg.GetChatId(),
		Type:      protoMessageTypeName(msg.GetType()),
		Content:   msg.GetContent(),
		IsEdited:  msg.GetIsEdited(),
		Timestamp: msg.GetCreatedAt().AsTime(),
	}
	if voice := msg.GetVoice(); voice != nil {
		out.Voice = &chathub.Voice{
			ObjectKey:       voice.GetObjectKey(),
			DurationSeconds: int(voice.GetDurationSeconds()),
			Waveform:        voice.GetWaveform(),
		}
	}

	return out, nil
}

func protoMessageTypeName(t v1.MessageType) string {
	switch t {
	case v1.MessageType_MESSAGE_TYPE_VOICE:
		return "voice"
	case v1.MessageType_MESSAGE_TYPE_VIDEO:
		return "video"
	case v1.MessageType_MESSAGE_TYPE_FILE:
		return "file"
	default:
		return "text"
	}
}

func withAuth(ctx context.Context, token string) context.Context {
	return metadata.AppendToOutgoingContext(ctx, authorizationKey, bearerPrefix+token)
}
