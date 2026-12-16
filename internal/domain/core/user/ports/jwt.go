package ports

import (
	"github.com/D1sordxr/arcane-chat-backend/internal/domain/core/user/entity"
	"github.com/D1sordxr/arcane-chat-backend/internal/domain/core/user/vo"
)

type TokenCreator interface {
	Do(user entity.User) (string, error)
}

type TokenParser interface {
	Do(tokenStr vo.JWTToken) (vo.IDClaims, vo.EmailClaims, error)
}
