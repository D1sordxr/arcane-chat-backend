package chat

import (
	"time"

	"github.com/google/uuid"
)

type Preview struct {
	ChatID       uuid.UUID      `json:"chat_id"`
	Name         string         `json:"name"`
	LastMessage  MessagePreview `json:"last_message,omitempty"`
	UnreadCount  int            `json:"unread_count,omitempty"`
	AvatarURL    string         `json:"avatar_url,omitempty"`
	Participants []Participant  `json:"participants"`
}

type VoicePreview struct {
	ObjectKey       string `json:"object_key"`
	DurationSeconds int    `json:"duration_seconds"`
	Waveform        []byte `json:"waveform,omitempty"`
}

type MessagePreview struct {
	ID        int64         `json:"id"`
	SenderID  uuid.UUID     `json:"sender_id"`
	Type      string        `json:"type"`
	Text      string        `json:"text"`
	Voice     *VoicePreview `json:"voice,omitempty"`
	IsEdited  bool          `json:"is_edited"`
	Timestamp time.Time     `json:"timestamp"`
}

type Participant struct {
	UserID    uuid.UUID `json:"user_id"`
	Username  string    `json:"username"`
	AvatarURL string    `json:"avatar_url,omitempty"`
	IsOnline  bool      `json:"is_online,omitempty"`
}

type MemberAddedEvent struct {
	ChatID uuid.UUID `json:"chat_id"`
	UserID uuid.UUID `json:"user_id"`
}
