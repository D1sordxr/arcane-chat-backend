package message

import (
	v1 "github.com/D1sordxr/arcane-chat-contracts/gen/go/arcanechat/v1"
)

type Handler = v1.MessageServiceServer

var _ Handler = (*HandlerImpl)(nil)
