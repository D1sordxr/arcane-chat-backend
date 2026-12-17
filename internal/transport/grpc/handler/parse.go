package handler

import (
	"github.com/google/uuid"

	"github.com/D1sordxr/arcane-chat-backend/internal/pkg/validate"
)

func ParseUUID(value string, field string) (uuid.UUID, error) {
	parsed, err := uuid.Parse(value)
	if err != nil {
		return uuid.Nil, &validate.Error{
			Violations: []validate.FieldViolation{{
				Field:   field,
				Rule:    "string.uuid",
				Message: "must be a valid UUID",
			}},
		}
	}

	return parsed, nil
}
