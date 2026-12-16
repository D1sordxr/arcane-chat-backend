package user

import (
	v1 "github.com/D1sordxr/arcane-chat-contracts/gen/go/arcanechat/v1"
)

type Handler = v1.UserServiceServer

var _ Handler = (*HandlerImpl)(nil)
