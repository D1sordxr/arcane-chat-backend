package user

import (
	"net/mail"
	"strings"
	"unicode/utf8"
)

type Email string

func NewEmail(raw string) (Email, error) {
	email := strings.ToLower(strings.TrimSpace(raw))

	if len(email) == 0 || utf8.RuneCountInString(email) > 255 {
		return "", ErrInvalidEmailLength
	}

	if _, err := mail.ParseAddress(email); err != nil {
		return "", ErrInvalidEmailFormat
	}

	return Email(email), nil
}

func (e Email) String() string {
	return string(e)
}
