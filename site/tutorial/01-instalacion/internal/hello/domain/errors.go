package domain

import "errors"

var (
	// ErrNotFound indicates that the requested value is missing.
	ErrNotFound = errors.New("not found")
	// ErrNotImplemented indicates that an operation is pending implementation.
	ErrNotImplemented = errors.New("not implemented")
)
