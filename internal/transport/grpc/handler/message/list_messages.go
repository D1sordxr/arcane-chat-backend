package message

import (
	"context"

	"google.golang.org/protobuf/types/known/timestamppb"

	v1 "github.com/D1sordxr/arcane-chat-contracts/gen/go/arcanechat/v1"

	"github.com/D1sordxr/arcane-chat-backend/internal/application/message/query"
	"github.com/D1sordxr/arcane-chat-backend/internal/pkg/validate"
	"github.com/D1sordxr/arcane-chat-backend/internal/transport/grpc/handler"
)

func (h *HandlerImpl) ListMessages(
	ctx context.Context,
	req *v1.ListMessagesRequest,
) (*v1.ListMessagesResponse, error) {
	callerID, err := handler.CallerID(ctx)
	if err != nil {
		return nil, err
	}

	if err = validate.Proto(req); err != nil {
		return nil, err
	}

	chatID, err := handler.ParseUUID(req.GetChatId(), "chat_id")
	if err != nil {
		return nil, err
	}

	out, err := h.uc.List(ctx, query.ListIn{
		CallerID: callerID,
		ChatID:   chatID,
		Limit:    int(req.GetPage().GetLimit()),
		Cursor:   req.GetPage().GetCursor(),
	})
	if err != nil {
		return nil, err
	}

	messages := make([]*v1.Message, 0, len(out.Messages))
	for _, message := range out.Messages {
		protoMsg := &v1.Message{
			MessageId: message.ID,
			ChatId:    req.GetChatId(),
			SenderId:  message.SenderID.String(),
			Type:      handler.ProtoMessageType(string(message.Type)),
			Content:   message.Text,
			IsEdited:  message.IsEdited,
			CreatedAt: timestamppb.New(message.Timestamp),
		}
		if message.Voice != nil {
			protoMsg.Voice = &v1.Voice{
				ObjectKey:       message.Voice.ObjectKey,
				DurationSeconds: handler.Int32(message.Voice.DurationSeconds),
				Waveform:        message.Voice.Waveform,
			}
		}
		messages = append(messages, protoMsg)
	}

	return &v1.ListMessagesResponse{
		Messages: messages,
		Page: &v1.PageResponse{
			Count:      handler.Int32(len(messages)),
			NextCursor: out.NextCursor,
			HasMore:    out.HasMore,
		},
	}, nil
}
