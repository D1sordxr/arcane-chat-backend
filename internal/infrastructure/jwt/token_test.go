package jwt_test

import (
	"errors"
	"log/slog"
	"testing"
	"time"

	jwtlib "github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"

	domainUser "github.com/D1sordxr/arcane-chat-backend/internal/domain/user"
	"github.com/D1sordxr/arcane-chat-backend/internal/infrastructure/jwt"
)

func TestTokenCreateAndParseRoundTrip(t *testing.T) {
	t.Parallel()

	userID := uuid.New()
	creator := jwt.NewTokenCreator("test-secret", time.Hour)
	parser := jwt.NewTokenParser(slog.New(slog.DiscardHandler), "test-secret")

	token, err := creator.Do(domainUser.User{
		UserID: userID,
		Email:  domainUser.Email("alice@example.com"),
	})
	if err != nil {
		t.Fatalf("Do() err = %v", err)
	}

	gotID, gotEmail, err := parser.Do(domainUser.JWTToken(token))
	if err != nil {
		t.Fatalf("Parse err = %v", err)
	}
	if string(gotID) != userID.String() {
		t.Errorf("id = %q, want %q", gotID, userID.String())
	}
	if string(gotEmail) != "alice@example.com" {
		t.Errorf("email = %q, want alice@example.com", gotEmail)
	}
}

func TestTokenParserRejectsWrongSecret(t *testing.T) {
	t.Parallel()

	creator := jwt.NewTokenCreator("secret-a", time.Hour)
	parser := jwt.NewTokenParser(slog.New(slog.DiscardHandler), "secret-b")

	token, err := creator.Do(domainUser.User{
		UserID: uuid.New(),
		Email:  domainUser.Email("bob@example.com"),
	})
	if err != nil {
		t.Fatalf("Do() err = %v", err)
	}

	if _, _, err = parser.Do(domainUser.JWTToken(token)); err == nil {
		t.Fatal("Parse err = nil, want signature error")
	}
}

func TestTokenExpiresWithConfiguredTTL(t *testing.T) {
	t.Parallel()

	creator := jwt.NewTokenCreator("test-secret", -time.Minute)
	parser := jwt.NewTokenParser(slog.New(slog.DiscardHandler), "test-secret")

	token, err := creator.Do(domainUser.User{
		UserID: uuid.New(),
		Email:  domainUser.Email("carol@example.com"),
	})
	if err != nil {
		t.Fatalf("Do() err = %v", err)
	}

	if _, _, err = parser.Do(domainUser.JWTToken(token)); !errors.Is(err, jwtlib.ErrTokenExpired) {
		t.Fatalf("Parse err = %v, want %v", err, jwtlib.ErrTokenExpired)
	}
}
