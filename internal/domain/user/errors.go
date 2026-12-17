package user

import "errors"

var (
	ErrDoesNotExist       = errors.New("user does not exist")
	ErrAlreadyExists      = errors.New("user already exists")
	ErrInvalidCredentials = errors.New("invalid credentials")
	ErrNotAllExist        = errors.New("not all users exist")
	ErrInvalidEmailLength = errors.New("invalid email length")
	ErrInvalidEmailFormat = errors.New("invalid email format")
)
