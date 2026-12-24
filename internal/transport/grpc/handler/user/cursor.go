package user

import (
	"encoding/base64"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"

	domainUser "github.com/D1sordxr/arcane-chat-backend/internal/domain/user"
	"github.com/D1sordxr/arcane-chat-backend/internal/pkg/validate"
)

const cursorIDSize = len(uuid.UUID{})

func encodeCursor(cursor domainUser.SearchCursor) string {
	raw := make([]byte, 0, cursorIDSize+len(cursor.Username))
	raw = append(raw, cursor.UserID[:]...)
	raw = append(raw, cursor.Username...)

	return base64.RawURLEncoding.EncodeToString(raw)
}

func decodeCursor(value string) (domainUser.SearchCursor, error) {
	if value == "" {
		return domainUser.SearchCursor{}, nil
	}

	raw, err := base64.RawURLEncoding.DecodeString(value)
	if err != nil || len(raw) <= cursorIDSize {
		return domainUser.SearchCursor{}, errInvalidCursor()
	}

	username := string(raw[cursorIDSize:])
	if !utf8.ValidString(username) || strings.ContainsRune(username, 0) {
		return domainUser.SearchCursor{}, errInvalidCursor()
	}

	return domainUser.SearchCursor{
		Username: username,
		UserID:   uuid.UUID(raw[:cursorIDSize]),
	}, nil
}

func errInvalidCursor() error {
	return &validate.Error{
		Violations: []validate.FieldViolation{{
			Field:   "cursor",
			Rule:    "cursor.invalid",
			Message: "must be next_cursor from a previous response",
		}},
	}
}
