package handler

import (
	"math"

	v1 "github.com/D1sordxr/arcane-chat-contracts/gen/go/arcanechat/v1"
)

func Int32(value int) int32 {
	switch {
	case value > math.MaxInt32:
		return math.MaxInt32
	case value < math.MinInt32:
		return math.MinInt32
	default:
		return int32(value)
	}
}

func ProtoMessageType(raw string) v1.MessageType {
	switch raw {
	case "text":
		return v1.MessageType_MESSAGE_TYPE_TEXT
	case "voice":
		return v1.MessageType_MESSAGE_TYPE_VOICE
	case "video":
		return v1.MessageType_MESSAGE_TYPE_VIDEO
	case "file":
		return v1.MessageType_MESSAGE_TYPE_FILE
	default:
		return v1.MessageType_MESSAGE_TYPE_TEXT
	}
}
