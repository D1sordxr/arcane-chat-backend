package user

import (
	"time"

	"github.com/google/uuid"
)

type User struct {
	UserID    uuid.UUID
	Email     Email
	Password  []byte
	Username  string
	CreatedAt time.Time
	UpdatedAt time.Time
}

func NewUser(
	userID uuid.UUID,
	username string,
	email Email,
	password []byte,
) User {
	now := time.Now()

	return User{
		UserID:    userID,
		Email:     email,
		Password:  password,
		Username:  username,
		CreatedAt: now,
		UpdatedAt: now,
	}
}
