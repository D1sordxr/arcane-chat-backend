package command

import (
	"context"
	"errors"

	"golang.org/x/crypto/bcrypt"

	"github.com/D1sordxr/arcane-chat-backend/internal/application/user/port"
	domainUser "github.com/D1sordxr/arcane-chat-backend/internal/domain/user"
)

type Login struct {
	provider port.Provider
	tokens   port.TokenCreator
}

func NewLogin(provider port.Provider, tokens port.TokenCreator) *Login {
	return &Login{provider: provider, tokens: tokens}
}

type LoginIn struct {
	Email    string
	Password string
}

type LoginOut struct {
	UserID   string
	Username string
	Token    string
}

func (c *Login) Handle(ctx context.Context, in LoginIn) (LoginOut, error) {
	email, err := domainUser.NewEmail(in.Email)
	if err != nil {
		return LoginOut{}, err
	}

	found, err := c.provider.ByEmail(ctx, email.String())
	if err != nil {
		if errors.Is(err, domainUser.ErrDoesNotExist) {
			return LoginOut{}, domainUser.ErrInvalidCredentials
		}
		return LoginOut{}, err
	}

	if err = bcrypt.CompareHashAndPassword(found.Password, []byte(in.Password)); err != nil {
		if errors.Is(err, bcrypt.ErrMismatchedHashAndPassword) {
			return LoginOut{}, domainUser.ErrInvalidCredentials
		}
		return LoginOut{}, err
	}

	token, err := c.tokens.Do(found)
	if err != nil {
		return LoginOut{}, err
	}

	return LoginOut{
		UserID:   found.UserID.String(),
		Username: found.Username,
		Token:    token,
	}, nil
}
