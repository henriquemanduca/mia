package domain

import (
	"errors"
	"fmt"
)

// Process exit codes returned by the mia CLI.
const (
	ExitOK       = 0
	ExitError    = 1
	ExitUsage    = 2
	ExitAuth     = 3
	ExitNotFound = 4
	ExitConflict = 5
	ExitNetwork  = 6
)

// AppError represents a structured CLI error mapped to a deterministic exit code.
type AppError struct {
	ExitCode int
	Code     string
	Message  string
	Hint     string
	Err      error
}

// Error implements the error interface.
func (e *AppError) Error() string {
	if e == nil {
		return ""
	}
	if e.Message != "" {
		return e.Message
	}
	if e.Err != nil {
		return e.Err.Error()
	}
	return e.Code
}

// Unwrap returns the underlying wrapped error, if any.
func (e *AppError) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.Err
}

// WithHint returns a copy of the error with an actionable hint attached.
func (e *AppError) WithHint(hint string) *AppError {
	if e == nil {
		return nil
	}
	cp := *e
	cp.Hint = hint
	return &cp
}

// NewUsageError constructs an error with ExitUsage.
func NewUsageError(msg string, hint ...string) *AppError {
	return &AppError{
		ExitCode: ExitUsage,
		Code:     "usage_error",
		Message:  msg,
		Hint:     firstOrEmpty(hint),
	}
}

// NewAuthError constructs an error with ExitAuth.
func NewAuthError(msg string, hint ...string) *AppError {
	return &AppError{
		ExitCode: ExitAuth,
		Code:     "auth_error",
		Message:  msg,
		Hint:     firstOrEmpty(hint),
	}
}

// NewNotFoundError constructs an error with ExitNotFound.
func NewNotFoundError(msg string, hint ...string) *AppError {
	return &AppError{
		ExitCode: ExitNotFound,
		Code:     "not_found",
		Message:  msg,
		Hint:     firstOrEmpty(hint),
	}
}

// NewConflictError constructs an error with ExitConflict.
func NewConflictError(msg string, hint ...string) *AppError {
	return &AppError{
		ExitCode: ExitConflict,
		Code:     "conflict",
		Message:  msg,
		Hint:     firstOrEmpty(hint),
	}
}

// NewNetworkError constructs an error with ExitNetwork.
func NewNetworkError(msg string, err error, hint ...string) *AppError {
	if msg == "" && err != nil {
		msg = fmt.Sprintf("network error: %v", err)
	}
	return &AppError{
		ExitCode: ExitNetwork,
		Code:     "network_error",
		Message:  msg,
		Hint:     firstOrEmpty(hint),
		Err:      err,
	}
}

// AsAppError extracts an *AppError if err wraps one.
func AsAppError(err error) (*AppError, bool) {
	var appErr *AppError
	if errors.As(err, &appErr) {
		return appErr, true
	}
	return nil, false
}

// ExitCodeOf returns the deterministic exit code for an error.
func ExitCodeOf(err error) int {
	if err == nil {
		return ExitOK
	}
	if appErr, ok := AsAppError(err); ok && appErr.ExitCode > 0 {
		return appErr.ExitCode
	}
	return ExitError
}

func firstOrEmpty(items []string) string {
	if len(items) == 0 {
		return ""
	}
	return items[0]
}
