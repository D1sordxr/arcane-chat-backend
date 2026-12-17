package message

import (
	"context"

	"google.golang.org/protobuf/types/known/timestamppb"

	v1 "github.com/D1sordxr/arcane-chat-contracts/gen/go/arcanechat/v1"

	"github.com/D1sordxr/arcane-chat-backend/internal/application/message/command"
	domainMessage "github.com/D1sordxr/arcane-chat-backend/internal/domain/message"
	"github.com/D1sordxr/arcane-chat-backend/internal/pkg/validate"
	"github.com/D1sordxr/arcane-chat-backend/internal/transport/grpc/handler"
)

func (h *HandlerImpl) SendVoiceMessage(
	ctx context.Context,
	req *v1.SendVoiceMessageRequest,
) (*v1.SendVoiceMessageResponse, error) {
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

	idempotencyKey, err := handler.ParseUUID(req.GetIdempotencyKey(), "idempotency_key")
	if err != nil {
		return nil, err
	}

	out, err := h.uc.SendVoice(ctx, command.SendVoiceIn{
		SenderID:        callerID,
		ChatID:          chatID,
		ObjectKey:       req.GetObjectKey(),
		DurationSeconds: int(req.GetDurationSeconds()),
		IdempotencyKey:  idempotencyKey,
	})
	if err != nil {
		return nil, err
	}

	return &v1.SendVoiceMessageResponse{Message: toProtoMessage(out.Message)}, nil
}

func toProtoMessage(message domainMessage.Message) *v1.Message {
	protoMsg := &v1.Message{
		MessageId: message.ID,
		ChatId:    message.ChatID.String(),
		SenderId:  message.UserID.String(),
		Type:      handler.ProtoMessageType(string(message.Type)),
		Content:   message.Content,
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

	return protoMsg
}
