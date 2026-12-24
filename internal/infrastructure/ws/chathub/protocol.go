package chathub

import (
	"context"
	"encoding/json"
	"time"

	"github.com/google/uuid"
)

const (
	OpSendMessage = "send_message"
	OpBroadcast   = "broadcast"
	OpSession     = "session"
)

const UnauthorizedMessage = "unauthorized"

type Request struct {
	ID        int             `json:"id,omitempty"`
	Operation string          `json:"operation"`
	Body      json.RawMessage `json:"body"`
}

type SendMessageBody struct {
	ChatID         string `json:"chat_id"`
	Content        string `json:"content"`
	IdempotencyKey string `json:"idempotency_key,omitempty"`
}

type Voice struct {
	ObjectKey       string `json:"object_key"`
	DurationSeconds int    `json:"duration_seconds"`
	Waveform        []byte `json:"waveform,omitempty"`
}

type Message struct {
	ID        int64     `json:"id"`
	UserID    string    `json:"user_id"`
	ChatID    string    `json:"chat_id"`
	Type      string    `json:"type,omitempty"`
	Content   string    `json:"content,omitempty"`
	Voice     *Voice    `json:"voice,omitempty"`
	IsEdited  bool      `json:"is_edited,omitempty"`
	Timestamp time.Time `json:"timestamp"`
}

type MemberAddedEvent struct {
	ChatID string `json:"chat_id"`
	UserID string `json:"user_id"`
}

type Response struct {
	ID            int    `json:"id,omitempty"`
	OperationType string `json:"operation_type"`
	Success       bool   `json:"success"`
	Data          any    `json:"data,omitempty"`
	Error         string `json:"error,omitempty"`
}

func SuccessResponse(id int, opType string, data any) Response {
	return Response{
		ID:            id,
		OperationType: opType,
		Success:       true,
		Data:          data,
	}
}

func ErrorResponse(id int, opType string, errMsg string) Response {
	return Response{
		ID:            id,
		OperationType: opType,
		Success:       false,
		Error:         errMsg,
	}
}

type Session struct {
	ConnID uuid.UUID
	UserID string
	Token  string
}

type OperationHandler interface {
	Handle(ctx context.Context, session Session, raw []byte) (Response, bool)
}
