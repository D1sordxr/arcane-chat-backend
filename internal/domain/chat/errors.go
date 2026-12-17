package chat

import "errors"

var (
	ErrShortName         = errors.New("chat name is too short")
	ErrInvalidMembersLen = errors.New("chat requires at least one member")
	ErrAccessDenied      = errors.New("chat access denied")
	ErrMemberExists      = errors.New("user is already a chat member")
)
