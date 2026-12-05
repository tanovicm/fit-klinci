// Package apperr marks errors that are meant for the user (for example a form
// field that is not filled in), so the HTTP layer can show them on the page
// instead of answering with a server error.
package apperr

import (
	"errors"
	"fmt"
)

// UserError is an error whose message can be shown to the user.
type UserError struct{ msg string }

func (e *UserError) Error() string { return e.msg }

// New creates a user error.
func New(msg string) error { return &UserError{msg: msg} }

// Newf creates a user error with fmt.Sprintf formatting.
func Newf(format string, args ...any) error { return &UserError{msg: fmt.Sprintf(format, args...)} }

// IsUser reports whether err (or an error it wraps or joins) is a user error.
func IsUser(err error) bool {
	var u *UserError
	return errors.As(err, &u)
}
