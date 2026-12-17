package command_test

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"go.uber.org/mock/gomock"
	"golang.org/x/crypto/bcrypt"

	"github.com/D1sordxr/arcane-chat-backend/internal/application/user/command"
	"github.com/D1sordxr/arcane-chat-backend/internal/application/user/port/mocks"
	domainUser "github.com/D1sordxr/arcane-chat-backend/internal/domain/user"
)

func TestLoginNormalizesEmailCase(t *testing.T) {
	t.Parallel()

	ctrl := gomock.NewController(t)
	provider := mocks.NewMockProvider(ctrl)
	tokens := mocks.NewMockTokenCreator(ctrl)

	hash, err := bcrypt.GenerateFromPassword([]byte("secret123"), bcrypt.MinCost)
	if err != nil {
		t.Fatalf("bcrypt: %v", err)
	}

	u := domainUser.User{
		UserID:   uuid.New(),
		Email:    domainUser.Email("alice@example.com"),
		Username: "alice",
		Password: hash,
	}

	provider.EXPECT().ByEmail(gomock.Any(), "alice@example.com").Return(u, nil)
	tokens.EXPECT().Do(u).Return("jwt-token", nil)

	cmd := command.NewLogin(provider, tokens)
	out, err := cmd.Handle(context.Background(), command.LoginIn{
		Email:    "  Alice@Example.COM ",
		Password: "secret123",
	})
	if err != nil {
		t.Fatalf("Login() err = %v", err)
	}
	if out.Token != "jwt-token" || out.UserID != u.UserID.String() {
		t.Errorf("out = %+v", out)
	}
}

func TestLoginReturnsInvalidCredentialsForUnknownUserAndWrongPassword(t *testing.T) {
	t.Parallel()

	t.Run("unknown_user", func(t *testing.T) {
		t.Parallel()
		ctrl := gomock.NewController(t)
		provider := mocks.NewMockProvider(ctrl)
		tokens := mocks.NewMockTokenCreator(ctrl)

		provider.EXPECT().ByEmail(gomock.Any(), "missing@example.com").Return(domainUser.User{}, domainUser.ErrDoesNotExist)

		cmd := command.NewLogin(provider, tokens)
		_, err := cmd.Handle(context.Background(), command.LoginIn{
			Email:    "missing@example.com",
			Password: "secret",
		})
		if !errors.Is(err, domainUser.ErrInvalidCredentials) {
			t.Fatalf("err = %v, want %v", err, domainUser.ErrInvalidCredentials)
		}
	})

	t.Run("wrong_password", func(t *testing.T) {
		t.Parallel()
		ctrl := gomock.NewController(t)
		provider := mocks.NewMockProvider(ctrl)
		tokens := mocks.NewMockTokenCreator(ctrl)

		hash, err := bcrypt.GenerateFromPassword([]byte("correct-pass"), bcrypt.MinCost)
		if err != nil {
			t.Fatalf("bcrypt: %v", err)
		}

		provider.EXPECT().ByEmail(gomock.Any(), "alice@example.com").Return(domainUser.User{
			UserID:   uuid.New(),
			Email:    domainUser.Email("alice@example.com"),
			Password: hash,
		}, nil)

		cmd := command.NewLogin(provider, tokens)
		_, err = cmd.Handle(context.Background(), command.LoginIn{
			Email:    "alice@example.com",
			Password: "wrong-password",
		})
		if !errors.Is(err, domainUser.ErrInvalidCredentials) {
			t.Fatalf("err = %v, want %v", err, domainUser.ErrInvalidCredentials)
		}
	})
}
