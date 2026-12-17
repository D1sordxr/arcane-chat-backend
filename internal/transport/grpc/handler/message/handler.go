package message

import (
	v1 "github.com/D1sordxr/arcane-chat-contracts/gen/go/arcanechat/v1"
)

var _ v1.MessageServiceServer = (*HandlerImpl)(nil)

type HandlerImpl struct {
	uc useCase
}

func NewHandler(uc useCase) *HandlerImpl {
	return &HandlerImpl{uc: uc}
}
