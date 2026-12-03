// Package errors defines the application's reusable, transport-independent
// error type.
//
// An *Error carries a Kind (the category a transport maps to a status code),
// a stable machine-readable Code, a Message that is safe to show to clients,
// and an optional Cause that stays internal. Domain and application code
// declare sentinels once and wrap causes onto them:
//
//	var ErrUserNotFound = errors.NotFound("user.not_found", "user not found")
//
//	return ErrUserNotFound.Wrap(err) // keeps the cause for logs
//
//	if errors.Is(err, ErrUserNotFound) { ... } // matches by Kind and Code
//
// Adapters translate Kind to their own status codes; this package has no
// HTTP, Fiber, or database dependency. Is, As, Join, New, and Unwrap forward
// to the standard library so callers can import this package in its place.
package errors

import (
	stderrors "errors"
	"fmt"
)

// Kind is the category of an error. Adapters map it to transport statuses.
type Kind uint8

// The zero Kind is KindInternal, so an *Error without a kind is never
// reported as a client error.
const (
	KindInternal         Kind = iota // unexpected failure; hide details
	KindInvalid                      // input fails validation or a business rule
	KindNotFound                     // the requested resource does not exist
	KindConflict                     // the request conflicts with current state
	KindUnauthenticated              // the caller is not authenticated
	KindPermissionDenied             // the caller may not perform the action
	KindUnavailable                  // a dependency is unavailable or timed out
)

var kindNames = [...]string{
	KindInternal:         "internal",
	KindInvalid:          "invalid",
	KindNotFound:         "not_found",
	KindConflict:         "conflict",
	KindUnauthenticated:  "unauthenticated",
	KindPermissionDenied: "permission_denied",
	KindUnavailable:      "unavailable",
}

// String returns the kind's snake_case name.
func (k Kind) String() string {
	if int(k) < len(kindNames) {
		return kindNames[k]
	}
	return fmt.Sprintf("kind(%d)", uint8(k))
}

// Error is an application error with a safe client message and an internal cause.
type Error struct {
	Kind    Kind
	Code    string // stable identifier, such as "user.not_found"
	Message string // safe to return to clients
	Cause   error  // internal detail; never shown to clients
}

// E returns a new *Error. Prefer the kind-specific constructors.
func E(kind Kind, code, message string) *Error {
	return &Error{Kind: kind, Code: code, Message: message}
}

// Invalid returns a KindInvalid error.
func Invalid(code, message string) *Error { return E(KindInvalid, code, message) }

// NotFound returns a KindNotFound error.
func NotFound(code, message string) *Error { return E(KindNotFound, code, message) }

// Conflict returns a KindConflict error.
func Conflict(code, message string) *Error { return E(KindConflict, code, message) }

// Unauthenticated returns a KindUnauthenticated error.
func Unauthenticated(code, message string) *Error { return E(KindUnauthenticated, code, message) }

// PermissionDenied returns a KindPermissionDenied error.
func PermissionDenied(code, message string) *Error { return E(KindPermissionDenied, code, message) }

// Unavailable returns a KindUnavailable error.
func Unavailable(code, message string) *Error { return E(KindUnavailable, code, message) }

// Internal returns a KindInternal error.
func Internal(code, message string) *Error { return E(KindInternal, code, message) }

// Error returns the code and message, followed by the cause when there is one.
// It is meant for logs, not for clients; use PublicMessage for clients.
func (e *Error) Error() string {
	s := e.Message
	if e.Code != "" {
		s = e.Code + ": " + s
	}
	if e.Cause != nil {
		s += ": " + e.Cause.Error()
	}
	return s
}

// Unwrap returns the cause.
func (e *Error) Unwrap() error { return e.Cause }

// Is reports whether target is an *Error with the same Kind and Code, so a
// wrapped copy still matches its sentinel. An error without a Code matches
// only itself.
func (e *Error) Is(target error) bool {
	t, ok := target.(*Error)
	if !ok || t == nil || e.Code == "" {
		return false
	}
	return e.Kind == t.Kind && e.Code == t.Code
}

// Wrap returns a copy of e with cause attached. e itself is not modified, so
// it is safe to call on a shared sentinel.
func (e *Error) Wrap(cause error) *Error {
	c := *e
	c.Cause = cause
	return &c
}

// WithMessage returns a copy of e with a different client message. The copy
// still matches e with Is.
func (e *Error) WithMessage(message string) *Error {
	c := *e
	c.Message = message
	return &c
}

// WithMessagef is WithMessage with fmt.Sprintf formatting.
func (e *Error) WithMessagef(format string, args ...any) *Error {
	return e.WithMessage(fmt.Sprintf(format, args...))
}

// KindOf returns the Kind of the first *Error in err's chain, or KindInternal
// when there is none. KindOf(nil) is KindInternal; check for nil first.
func KindOf(err error) Kind {
	if e, ok := AsError(err); ok {
		return e.Kind
	}
	return KindInternal
}

// CodeOf returns the Code of the first *Error in err's chain, or "".
func CodeOf(err error) string {
	if e, ok := AsError(err); ok {
		return e.Code
	}
	return ""
}

// PublicMessage returns a message that is safe to show to clients. Internal
// errors and errors outside this package yield fallback, never err's text.
func PublicMessage(err error, fallback string) string {
	e, ok := AsError(err)
	if !ok || e.Kind == KindInternal || e.Message == "" {
		return fallback
	}
	return e.Message
}

// AsError returns the first *Error in err's chain.
func AsError(err error) (*Error, bool) {
	var e *Error
	if stderrors.As(err, &e) && e != nil {
		return e, true
	}
	return nil, false
}

// Standard library forwards, so this package can replace the "errors" import.

// New forwards to the standard library errors.New.
func New(text string) error { return stderrors.New(text) }

// Is forwards to the standard library errors.Is.
func Is(err, target error) bool { return stderrors.Is(err, target) }

// As forwards to the standard library errors.As.
func As(err error, target any) bool { return stderrors.As(err, target) }

// Join forwards to the standard library errors.Join.
func Join(errs ...error) error { return stderrors.Join(errs...) }

// Unwrap forwards to the standard library errors.Unwrap.
func Unwrap(err error) error { return stderrors.Unwrap(err) }
