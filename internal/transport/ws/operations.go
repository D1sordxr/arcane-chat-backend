package ws

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/D1sordxr/arcane-chat-backend/internal/infrastructure/ws/chathub"
)

type MessageSender interface {
	SendMessage(
		ctx context.Context,
		token string,
		chatID string,
		content string,
		idempotencyKey string,
	) (chathub.Message, error)
}

type OperationHandler struct {
	log    *slog.Logger
	sender MessageSender
}

func NewOperationHandler(log *slog.Logger, sender MessageSender) *OperationHandler {
	return &OperationHandler{
		log:    log,
		sender: sender,
	}
}

func (h *OperationHandler) Handle(ctx context.Context, session chathub.Session, raw []byte) (chathub.Response, bool) {
	var req chathub.Request
	if err := json.Unmarshal(raw, &req); err != nil {
		return chathub.ErrorResponse(0, "unknown", "invalid operation format"), false
	}

	switch req.Operation {
	case chathub.OpSendMessage:
		return h.handleSendMessage(ctx, session, req)
	default:
		return chathub.ErrorResponse(req.ID, req.Operation, "unsupported operation"), false
	}
}

func (h *OperationHandler) handleSendMessage(
	ctx context.Context,
	session chathub.Session,
	req chathub.Request,
) (chathub.Response, bool) {
	var body chathub.SendMessageBody
	if err := json.Unmarshal(req.Body, &body); err != nil {
		return chathub.ErrorResponse(req.ID, chathub.OpSendMessage, "invalid message payload"), false
	}

	if body.ChatID == "" || body.Content == "" {
		return chathub.ErrorResponse(req.ID, chathub.OpSendMessage, "chat_id and content are required"), false
	}

	msg, err := h.sender.SendMessage(ctx, session.Token, body.ChatID, body.Content, body.IdempotencyKey)
	if err != nil {
		code := status.Code(err)
		if code == codes.Unauthenticated {
			h.log.Warn("WebSocket session token rejected by api",
				"conn_id", session.ConnID.String(),
				"user_id", session.UserID,
			)
			return chathub.ErrorResponse(req.ID, chathub.OpSendMessage, chathub.UnauthorizedMessage), true
		}

		h.log.Warn("SendMessage RPC failed",
			"conn_id", session.ConnID.String(),
			"user_id", session.UserID,
			"chat_id", body.ChatID,
			"code", code.String(),
			"error", err.Error(),
		)

		return chathub.ErrorResponse(req.ID, chathub.OpSendMessage, clientErrorMessage(err)), false
	}

	return chathub.SuccessResponse(req.ID, chathub.OpSendMessage, msg), false
}

func clientErrorMessage(err error) string {
	var grpcErr interface{ GRPCStatus() *status.Status }
	if errors.As(err, &grpcErr) {
		st := grpcErr.GRPCStatus()
		switch st.Code() {
		case codes.InvalidArgument, codes.PermissionDenied, codes.NotFound:
			return st.Message()
		default:
			return "failed to send message"
		}
	}

	return "failed to send message"
}
