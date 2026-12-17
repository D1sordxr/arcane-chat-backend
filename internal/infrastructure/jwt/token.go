package jwt

import (
	"fmt"
	"log/slog"
	"time"

	jwtlib "github.com/golang-jwt/jwt/v5"

	"github.com/D1sordxr/arcane-chat-backend/internal/domain/core/user/entity"
	"github.com/D1sordxr/arcane-chat-backend/internal/domain/core/user/vo"
)

const (
	idClaim     = "uid"
	emailClaim  = "email"
	expClaim    = "exp"
	expDuration = 48 * time.Hour
)

type TokenCreator struct {
	secretKey string
}

func NewTokenCreator(secretKey string) *TokenCreator {
	return &TokenCreator{secretKey: secretKey}
}

func (c *TokenCreator) Do(user entity.User) (string, error) {
	token := jwtlib.New(jwtlib.SigningMethodHS256)

	claims := token.Claims.(jwtlib.MapClaims)
	claims[idClaim] = user.UserID
	claims[emailClaim] = user.Email.String()
	claims[expClaim] = time.Now().Add(expDuration).Unix()

	tokenString, err := token.SignedString([]byte(c.secretKey))
	if err != nil {
		return "", err
	}

	return tokenString, nil
}

type TokenParser struct {
	log       *slog.Logger
	secretKey string
}

func NewTokenParser(log *slog.Logger, secretKey string) *TokenParser {
	return &TokenParser{
		log:       log,
		secretKey: secretKey,
	}
}

func (p *TokenParser) Do(tokenStr vo.JWTToken) (vo.IDClaims, vo.EmailClaims, error) {
	token, err := jwtlib.Parse(string(tokenStr), func(token *jwtlib.Token) (any, error) {
		if _, ok := token.Method.(*jwtlib.SigningMethodHMAC); !ok {
			return nil, fmt.Errorf("unexpected signing method: %v", token.Header["alg"])
		}
		return []byte(p.secretKey), nil
	})
	if err != nil {
		return "", "", fmt.Errorf("failed to parse token: %w", err)
	}

	claims, ok := token.Claims.(jwtlib.MapClaims)
	if !ok {
		return "", "", fmt.Errorf("invalid token claims format")
	}

	id, ok := claims[idClaim].(string)
	if !ok {
		return "", "", fmt.Errorf("id claim missing or invalid")
	}

	email, ok := claims[emailClaim].(string)
	if !ok {
		return "", "", fmt.Errorf("email claim missing or invalid")
	}

	p.log.Debug("JWT claims parsed", "id", id)

	return vo.IDClaims(id), vo.EmailClaims(email), nil
}
