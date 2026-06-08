package store

import "errors"

var (
	ErrTaskNotFound   = errors.New("task not found")
	ErrStatusConflict = errors.New("unexpected task status")
)
