package tenanthttp

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"mime"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/gofiber/fiber/v3"
	tenant "golang-hexagonal-base/internal/modules/tenant/domain"
	"golang-hexagonal-base/internal/shared/helpers"
	"golang-hexagonal-base/internal/shared/pagination"
)

const RequestTimeout = 5 * time.Second

type actorLocalKey struct{}

var safeCorrelationID = regexp.MustCompile(`^[a-zA-Z0-9._:-]{1,128}$`)

// TokenVerifier validates a bearer JWT and returns its subject claim.
type TokenVerifier interface {
	Verify(encoded string) (string, error)
}

// UserProvisioningChecker confirms that a JWT subject exists in global users.
type UserProvisioningChecker interface {
	EnsureProvisionedUser(ctx context.Context, actor tenant.UserID) error
}

// CorrelationMiddleware propagates a validated X-Request-ID header or generates
// one, attaching it to the Fiber request context for structured logs.
func CorrelationMiddleware() fiber.Handler {
	return func(c fiber.Ctx) error {
		corrID := strings.TrimSpace(c.Get("X-Request-ID"))
		if !safeCorrelationID.MatchString(corrID) {
			corrID = strings.ToLower(rand.Text())
		}
		corrID = strings.Clone(corrID)
		c.Set("X-Request-ID", corrID)
		c.SetContext(helpers.WithCorrelationID(c.Context(), corrID))
		return c.Next()
	}
}

// BearerAuthMiddleware authenticates a bearer JWT and confirms the subject is a
// provisioned global user. Tokens and request bodies are never logged.
func BearerAuthMiddleware(verifier TokenVerifier, users UserProvisioningChecker, logger *slog.Logger) fiber.Handler {
	return func(c fiber.Ctx) error {
		header := strings.TrimSpace(c.Get(fiber.HeaderAuthorization))
		scheme, rawToken, hasSep := strings.Cut(header, " ")
		rawToken = strings.TrimSpace(rawToken)
		if !hasSep || !strings.EqualFold(scheme, "Bearer") || rawToken == "" || strings.ContainsAny(rawToken, " \t\r\n") {
			logAuthDenial(c, logger, "", "missing_or_malformed_bearer")
			return tenant.ErrUnauthenticated
		}
		subject, err := verifier.Verify(rawToken)
		if err != nil {
			logAuthDenial(c, logger, "", "invalid_token")
			return tenant.ErrUnauthenticated
		}
		actor := tenant.UserID(strings.Clone(subject))
		ctx, cancel := context.WithTimeout(c.Context(), RequestTimeout)
		defer cancel()
		if err := users.EnsureProvisionedUser(ctx, actor); err != nil {
			if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
				return err
			}
			return err
		}
		c.Locals(actorLocalKey{}, actor)
		return c.Next()
	}
}

func logAuthDenial(c fiber.Ctx, logger *slog.Logger, actor tenant.UserID, outcome string) {
	if logger == nil {
		return
	}
	wsID := strings.Clone(strings.TrimSpace(c.Params("workspaceID")))
	logger.WarnContext(c.Context(), "tenant authentication denied",
		"correlation_id", helpers.CorrelationID(c.Context()),
		"actor_id", string(actor),
		"tenant_id", wsID,
		"action", c.Method()+" "+strings.Clone(c.Path()),
		"outcome", outcome,
	)
}

// ActorFromCtx returns the authenticated UserID stored by BearerAuthMiddleware.
func ActorFromCtx(c fiber.Ctx) (tenant.UserID, error) {
	actor, ok := c.Locals(actorLocalKey{}).(tenant.UserID)
	if !ok || strings.TrimSpace(string(actor)) == "" {
		return "", tenant.ErrUnauthenticated
	}
	return actor, nil
}

// StrictBool rejects JSON null instead of coercing it to false.
type StrictBool bool

func (b *StrictBool) UnmarshalJSON(data []byte) error {
	trimmed := bytes.TrimSpace(data)
	if bytes.Equal(trimmed, []byte("null")) {
		return errors.New("boolean field must not be null")
	}
	var raw bool
	if err := json.Unmarshal(trimmed, &raw); err != nil {
		return err
	}
	*b = StrictBool(raw)
	return nil
}

// DecodeStrictJSON enforces application/json and decodes a single JSON object
// while rejecting unknown fields (such as forged tenant_id or ownership fields).
func DecodeStrictJSON(c fiber.Ctx, dst any) error {
	mediaType, _, err := mime.ParseMediaType(c.Get(fiber.HeaderContentType))
	if err != nil || mediaType != fiber.MIMEApplicationJSON {
		return fiber.NewError(fiber.StatusUnsupportedMediaType, "application/json required")
	}
	body := c.Body()
	if len(bytes.TrimSpace(body)) == 0 {
		return fiber.NewError(fiber.StatusBadRequest, "invalid JSON body")
	}
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		return fiber.NewError(fiber.StatusBadRequest, "invalid JSON body")
	}
	var trailing any
	if err := dec.Decode(&trailing); !errors.Is(err, io.EOF) {
		return fiber.NewError(fiber.StatusBadRequest, "invalid JSON body")
	}
	return nil
}

// BindPathParam extracts and clones a required nonblank URI parameter.
func BindPathParam(c fiber.Ctx, name, invalidMsg string) (string, error) {
	val := strings.TrimSpace(c.Params(name))
	if val == "" {
		return "", fiber.NewError(fiber.StatusBadRequest, invalidMsg)
	}
	return strings.Clone(val), nil
}

// BindPagination parses optional page and page_size query parameters.
func BindPagination(c fiber.Ctx) (page, pageSize int, err error) {
	var request struct {
		Page     string `query:"page"`
		PageSize string `query:"page_size"`
	}
	if err := c.Bind().Query(&request); err != nil {
		return 0, 0, fiber.NewError(fiber.StatusBadRequest, "invalid pagination")
	}
	for name := range c.Queries() {
		if name != "page" && name != "page_size" {
			return 0, 0, fiber.NewError(fiber.StatusBadRequest, "unknown query parameter")
		}
	}
	page, pageSize = 1, pagination.DefaultPageSize
	if request.Page != "" {
		if page, err = strconv.Atoi(request.Page); err != nil || page < 1 {
			return 0, 0, fiber.NewError(fiber.StatusBadRequest, "invalid page")
		}
	}
	if request.PageSize != "" {
		if pageSize, err = strconv.Atoi(request.PageSize); err != nil || pageSize < 1 || pageSize > pagination.MaxPageSize {
			return 0, 0, fiber.NewError(fiber.StatusBadRequest, "invalid page size")
		}
	}
	return page, pageSize, nil
}
