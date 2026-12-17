package message

import (
	"time"

	"github.com/google/uuid"
)

type Type string

const (
	TypeText  Type = "text"
	TypeVoice Type = "voice"
	TypeVideo Type = "video"
	TypeFile  Type = "file"
)

type Voice struct {
	ObjectKey       string `json:"object_key"`
	DurationSeconds int    `json:"duration_seconds"`
	Waveform        []byte `json:"waveform,omitempty"`
}

type Message struct {
	ID             int64     `json:"id"`
	UserID         uuid.UUID `json:"user_id"`
	ChatID         uuid.UUID `json:"chat_id"`
	Type           Type      `json:"type,omitempty"`
	Content        string    `json:"content,omitempty"`
	Voice          *Voice    `json:"voice,omitempty"`
	IsEdited       bool      `json:"is_edited,omitempty"`
	Timestamp      time.Time `json:"timestamp"`
	IdempotencyKey uuid.UUID `json:"-"`
}

type Preview struct {
	ID        int64     `json:"id"`
	SenderID  uuid.UUID `json:"sender_id"`
	Type      Type      `json:"type"`
	Text      string    `json:"text"`
	Voice     *Voice    `json:"voice,omitempty"`
	IsEdited  bool      `json:"is_edited"`
	Timestamp time.Time `json:"timestamp"`
}

type ReadFilter struct {
	ChatID uuid.UUID `json:"chat_id"`
	Limit  int       `json:"limit,omitempty"`
	Cursor int64     `json:"cursor,omitempty"`
}

type SaveVoiceData struct {
	UserID          uuid.UUID
	ChatID          uuid.UUID
	ObjectKey       string
	DurationSeconds int
	Waveform        []byte
	IdempotencyKey  uuid.UUID
}
