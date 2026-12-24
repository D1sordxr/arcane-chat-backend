package message

import (
	"strings"

	"github.com/google/uuid"
)

const voiceObjectSeparator = "/"

func NewVoiceObjectKey(chatID uuid.UUID) string {
	return chatID.String() + voiceObjectSeparator + uuid.NewString()
}

func ValidateVoiceObjectKey(chatID uuid.UUID, objectKey string) error {
	owner, object, found := strings.Cut(objectKey, voiceObjectSeparator)
	if !found || owner != chatID.String() {
		return ErrInvalidVoiceObject
	}

	if _, err := uuid.Parse(object); err != nil {
		return ErrInvalidVoiceObject
	}

	return nil
}
