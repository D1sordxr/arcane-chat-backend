package entity

import (
	"time"

	"github.com/google/uuid"
)

type Message struct {
	ID        int64     `json:"id"`
	UserID    uuid.UUID `json:"user_id"`
	ChatID    uuid.UUID `json:"chat_id"`
	Content   string    `json:"content"`
	Timestamp time.Time `json:"timestamp"`
}

type MessageForPreview struct {
	ID        int64     `json:"id"`
	SenderID  uuid.UUID `json:"sender_id"`
	Text      string    `json:"text"`
	Timestamp time.Time `json:"timestamp"`
}
