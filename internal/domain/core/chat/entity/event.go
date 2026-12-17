package entity

import "github.com/google/uuid"

type MemberAddedEvent struct {
	ChatID uuid.UUID `json:"chat_id"`
	UserID uuid.UUID `json:"user_id"`
}
