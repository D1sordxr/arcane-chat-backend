package user

import "github.com/google/uuid"

type Summary struct {
	UserID   uuid.UUID
	Username string
}

type SearchCursor struct {
	Username string
	UserID   uuid.UUID
}

type SearchFilter struct {
	Query  string
	Limit  int
	Cursor SearchCursor
}
