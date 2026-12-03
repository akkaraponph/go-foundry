package httpresponse

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"testing"

	"github.com/gofiber/fiber/v3"
	apperrors "golang-hexagonal-base/internal/shared/errors"
)

func TestErrorStatus(t *testing.T) {
	notFound := apperrors.NotFound("user.not_found", "user not found")
	tests := []struct {
		name         string
		err          error
		wantStatus   int
		wantMessage  string
		wantExpected bool
	}{
		{"fiber error", fiber.NewError(http.StatusBadRequest, "invalid page"), http.StatusBadRequest, "invalid page", true},
		{"wrapped app error", fmt.Errorf("get: %w", notFound.Wrap(errors.New("secret detail"))), http.StatusNotFound, "user not found", true},
		{"invalid", apperrors.Invalid("x", "bad"), http.StatusUnprocessableEntity, "bad", true},
		{"conflict", apperrors.Conflict("x", "taken"), http.StatusConflict, "taken", true},
		{"unauthenticated", apperrors.Unauthenticated("x", "sign in"), http.StatusUnauthorized, "sign in", true},
		{"permission denied", apperrors.PermissionDenied("x", "no"), http.StatusForbidden, "no", true},
		{"unavailable", apperrors.Unavailable("x", "try later"), http.StatusServiceUnavailable, "try later", true},
		{"internal app error", apperrors.Internal("db", "password rejected"), http.StatusInternalServerError, "internal server error", false},
		{"plain error", errors.New("pq: connection refused"), http.StatusInternalServerError, "internal server error", false},
		{"context error", context.DeadlineExceeded, http.StatusInternalServerError, "internal server error", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			status, message, expected := ErrorStatus(tt.err)
			if status != tt.wantStatus || message != tt.wantMessage || expected != tt.wantExpected {
				t.Fatalf("ErrorStatus = %d %q %v, want %d %q %v",
					status, message, expected, tt.wantStatus, tt.wantMessage, tt.wantExpected)
			}
		})
	}
}
