package command

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"golang.org/x/crypto/bcrypt"

	"github.com/D1sordxr/arcane-chat-backend/internal/application/user/port"
	"github.com/D1sordxr/arcane-chat-backend/internal/domain/user"
)

type Register struct {
	repo port.Repository
}

func NewRegister(repo port.Repository) *Register {
	return &Register{repo: repo}
}

type RegisterIn struct {
	Username string
	Email    string
	Password string
}

type RegisterOut struct {
	UserID uuid.UUID
}

func (c *Register) Handle(ctx context.Context, in RegisterIn) (RegisterOut, error) {
	email, err := user.NewEmail(in.Email)
	if err != nil {
		return RegisterOut{}, err
	}

	hash, err := bcrypt.GenerateFromPassword([]byte(in.Password), bcrypt.DefaultCost)
	if err != nil {
		return RegisterOut{}, fmt.Errorf("hash password: %w", err)
	}

	userID := uuid.New()

	if err = c.repo.Save(ctx, user.NewUser(userID, in.Username, email, hash)); err != nil {
		return RegisterOut{}, err
	}

	return RegisterOut{UserID: userID}, nil
}
