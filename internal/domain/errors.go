package domain

import "errors"

var (
	ErrNotFound      = errors.New("not found")
	ErrAlreadyExists = errors.New("already exists")
	ErrInvalid       = errors.New("invalid")
	ErrConflict      = errors.New("conflict")
	ErrForbidden     = errors.New("forbidden")

	ErrQuizNotScheduled        = errors.New("quiz not scheduled")
	ErrQuizNotStarted          = errors.New("quiz not started")
	ErrQuizClosed              = errors.New("quiz closed")
	ErrAttemptAlreadyExists    = errors.New("attempt already exists")
	ErrAttemptAlreadySubmitted = errors.New("attempt already submitted")
)
