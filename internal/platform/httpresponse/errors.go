package httpresponse

import (
	"github.com/gofiber/fiber/v3"
	apperrors "golang-hexagonal-base/internal/shared/errors"
)

const internalErrorMessage = "internal server error"

// StatusForKind returns the HTTP status for an application error kind.
func StatusForKind(kind apperrors.Kind) int {
	switch kind {
	case apperrors.KindInvalid:
		return fiber.StatusUnprocessableEntity
	case apperrors.KindNotFound:
		return fiber.StatusNotFound
	case apperrors.KindConflict:
		return fiber.StatusConflict
	case apperrors.KindUnauthenticated:
		return fiber.StatusUnauthorized
	case apperrors.KindPermissionDenied:
		return fiber.StatusForbidden
	case apperrors.KindUnavailable:
		return fiber.StatusServiceUnavailable
	default:
		return fiber.StatusInternalServerError
	}
}

// ErrorStatus returns the HTTP status and client-safe message for err.
// A *fiber.Error keeps its code and message, and an application error is
// mapped by its kind. Anything else, and any application error of kind
// internal, becomes a 500 with a generic message. expected is false for those
// unexpected failures, which the caller should log.
func ErrorStatus(err error) (status int, message string, expected bool) {
	var fiberErr *fiber.Error
	if apperrors.As(err, &fiberErr) {
		return fiberErr.Code, fiberErr.Message, true
	}
	if appErr, ok := apperrors.AsError(err); ok && appErr.Kind != apperrors.KindInternal {
		return StatusForKind(appErr.Kind), apperrors.PublicMessage(appErr, internalErrorMessage), true
	}
	return fiber.StatusInternalServerError, internalErrorMessage, false
}
