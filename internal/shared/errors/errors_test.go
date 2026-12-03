package errors_test

import (
	"context"
	stderrors "errors"
	"fmt"
	"testing"

	apperrors "golang-hexagonal-base/internal/shared/errors"
)

var errUserNotFound = apperrors.NotFound("user.not_found", "user not found")

func TestWrappedErrorMatchesSentinel(t *testing.T) {
	cause := stderrors.New("row missing")
	err := fmt.Errorf("get user: %w", errUserNotFound.Wrap(cause))

	if !apperrors.Is(err, errUserNotFound) {
		t.Fatal("wrapped error does not match its sentinel")
	}
	if !apperrors.Is(err, cause) {
		t.Fatal("wrapped error does not match its cause")
	}
	if errUserNotFound.Cause != nil {
		t.Fatal("Wrap modified the shared sentinel")
	}
	if got := apperrors.KindOf(err); got != apperrors.KindNotFound {
		t.Fatalf("KindOf = %v, want %v", got, apperrors.KindNotFound)
	}
	if got := apperrors.CodeOf(err); got != "user.not_found" {
		t.Fatalf("CodeOf = %q", got)
	}
}

func TestIsComparesKindAndCode(t *testing.T) {
	tests := []struct {
		name   string
		err    error
		target error
		want   bool
	}{
		{"same kind and code", apperrors.NotFound("a", "x"), apperrors.NotFound("a", "y"), true},
		{"different code", apperrors.NotFound("a", "x"), apperrors.NotFound("b", "x"), false},
		{"different kind", apperrors.NotFound("a", "x"), apperrors.Conflict("a", "x"), false},
		{"message override still matches", errUserNotFound.WithMessage("no such user"), errUserNotFound, true},
		{"empty code does not match a copy", apperrors.Invalid("", "x"), apperrors.Invalid("", "x"), false},
		{"typed nil target", apperrors.Invalid("a", "x"), (*apperrors.Error)(nil), false},
		{"plain error target", apperrors.Invalid("a", "x"), stderrors.New("a: x"), false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := apperrors.Is(tt.err, tt.target); got != tt.want {
				t.Fatalf("Is = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestPublicMessageHidesInternalDetails(t *testing.T) {
	const fallback = "internal server error"
	tests := []struct {
		name string
		err  error
		want string
	}{
		{"client error", errUserNotFound.Wrap(stderrors.New("secret dsn")), "user not found"},
		{"internal kind", apperrors.Internal("db.down", "database password rejected"), fallback},
		{"plain error", stderrors.New("pq: password authentication failed"), fallback},
		{"context error", context.DeadlineExceeded, fallback},
		{"empty message", apperrors.Invalid("x", ""), fallback},
		{"nil", nil, fallback},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := apperrors.PublicMessage(tt.err, fallback); got != tt.want {
				t.Fatalf("PublicMessage = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestKindOfDefaultsToInternal(t *testing.T) {
	for _, err := range []error{nil, stderrors.New("boom"), &apperrors.Error{Code: "x"}} {
		if got := apperrors.KindOf(err); got != apperrors.KindInternal {
			t.Fatalf("KindOf(%v) = %v, want internal", err, got)
		}
	}
}

func TestErrorString(t *testing.T) {
	err := apperrors.Conflict("user.email_taken", "email already exists").Wrap(stderrors.New("duplicate key"))
	want := "user.email_taken: email already exists: duplicate key"
	if got := err.Error(); got != want {
		t.Fatalf("Error = %q, want %q", got, want)
	}
	if got := apperrors.Invalid("", "bad input").Error(); got != "bad input" {
		t.Fatalf("Error without code = %q", got)
	}
}

func TestAsErrorFindsErrorInJoin(t *testing.T) {
	err := apperrors.Join(stderrors.New("first"), errUserNotFound)
	got, ok := apperrors.AsError(err)
	if !ok || got.Code != "user.not_found" {
		t.Fatalf("AsError = %v, %v", got, ok)
	}
}

func TestKindString(t *testing.T) {
	if got := apperrors.KindPermissionDenied.String(); got != "permission_denied" {
		t.Fatalf("String = %q", got)
	}
	if got := apperrors.Kind(200).String(); got != "kind(200)" {
		t.Fatalf("String = %q", got)
	}
}
