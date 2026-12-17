package jwt_test

import (
	"io"
	"log/slog"
	"testing"

	"github.com/google/uuid"

	domainUser "github.com/D1sordxr/arcane-chat-backend/internal/domain/user"
	"github.com/D1sordxr/arcane-chat-backend/internal/infrastructure/jwt"
)

func TestTokenCreateAndParseRoundTrip(t *testing.T) {
	t.Parallel()

	userID := uuid.New()
	creator := jwt.NewTokenCreator("test-secret")
	parser := jwt.NewTokenParser(slog.New(slog.NewTextHandler(io.Discard, nil)), "test-secret")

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

	creator := jwt.NewTokenCreator("secret-a")
	parser := jwt.NewTokenParser(slog.New(slog.NewTextHandler(io.Discard, nil)), "secret-b")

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
