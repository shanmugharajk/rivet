package cli

import "fmt"

// UsageError means the command was called wrong, e.g. a missing argument (exit code 2).
type UsageError struct {
	message string
}

// Error makes UsageError an error; the error interface needs only this method.
func (u *UsageError) Error() string {
	return u.message
}

// Usagef builds a UsageError from a format string, like fmt.Sprintf.
func Usagef(format string, args ...any) *UsageError {
	return &UsageError{message: fmt.Sprintf(format, args...)}
}
