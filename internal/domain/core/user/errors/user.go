package errors

import "errors"

var (
	ErrUserDoesNotExist   = errors.New("user does not exist")
	ErrUserAlreadyExists  = errors.New("user already exists")
	ErrInvalidCredentials = errors.New("invalid credentials")
	ErrNotAllUsersExist   = errors.New("not all users exist")
)
