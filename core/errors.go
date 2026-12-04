package core

import (
	"errors"
	"sort"
	"strings"
)

// Sentinel errors understood by the framework. Providers should wrap or return
// these values; any other error is treated as an internal error and is never
// shown to the browser.
var (
	ErrNotFound    = errors.New("admin: not found")
	ErrForbidden   = errors.New("admin: forbidden")
	ErrConflict    = errors.New("admin: conflict")
	ErrUnsupported = errors.New("admin: unsupported operation")
	ErrUnavailable = errors.New("admin: unavailable")
	ErrValidation  = errors.New("admin: validation failed")
)

// ValidationError carries safe, field-level messages. Messages must not be
// derived from credentials or database internals.
type ValidationError struct {
	Fields map[string]string
}

func (e *ValidationError) Error() string {
	if e == nil || len(e.Fields) == 0 {
		return ErrValidation.Error()
	}
	names := make([]string, 0, len(e.Fields))
	for name := range e.Fields {
		names = append(names, name)
	}
	sort.Strings(names)
	parts := make([]string, 0, len(names))
	for _, name := range names {
		parts = append(parts, name+": "+e.Fields[name])
	}
	return ErrValidation.Error() + ": " + strings.Join(parts, "; ")
}

func (e *ValidationError) Unwrap() error { return ErrValidation }

// NewValidationError builds a field validation error.
func NewValidationError(fields map[string]string) error {
	cp := make(map[string]string, len(fields))
	for k, v := range fields {
		cp[k] = v
	}
	return &ValidationError{Fields: cp}
}

// FieldErrors returns the field messages carried by err, if any.
func FieldErrors(err error) map[string]string {
	var ve *ValidationError
	if errors.As(err, &ve) && ve != nil {
		return ve.Fields
	}
	return nil
}

// ErrorCode maps an error to a stable, non-sensitive audit/HTTP code.
func ErrorCode(err error) string {
	switch {
	case err == nil:
		return ""
	case errors.Is(err, ErrNotFound):
		return "not_found"
	case errors.Is(err, ErrForbidden):
		return "forbidden"
	case errors.Is(err, ErrConflict):
		return "conflict"
	case errors.Is(err, ErrUnsupported):
		return "unsupported"
	case errors.Is(err, ErrValidation):
		return "validation"
	case errors.Is(err, ErrUnavailable):
		return "unavailable"
	default:
		return "internal"
	}
}
