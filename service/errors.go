package service

import "errors"

type ErrorCode string

const (
	ErrInvalidArgument ErrorCode = "invalid_argument"
	ErrNotFound        ErrorCode = "not_found"
	ErrConflict        ErrorCode = "conflict"
	ErrUnavailable     ErrorCode = "unavailable"
)

type Error struct {
	Code    ErrorCode
	Message string
}

func (e *Error) Error() string {
	return e.Message
}

func errorf(code ErrorCode, message string) error {
	return &Error{
		Code:    code,
		Message: message,
	}
}

func IsCode(err error, code ErrorCode) bool {
	var serviceErr *Error
	if !errors.As(err, &serviceErr) {
		return false
	}

	return serviceErr.Code == code
}
