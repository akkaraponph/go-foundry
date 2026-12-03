// Package middlewares contains HTTP middleware shared by API adapters.
package middlewares

import (
	"context"
	"log/slog"
	"strings"

	httputils "go-foundry/internal/adapters/http/utils"
	tenant "go-foundry/internal/modules/tenant/domain"
	apperrors "go-foundry/internal/shared/errors"

	"github.com/gofiber/fiber/v3"
)

type actorLocalKey struct{}

var ErrUnauthenticated = apperrors.Unauthenticated("auth.unauthenticated", "authentication required")

// TokenVerifier validates a bearer JWT and returns its subject claim.
type TokenVerifier interface {
	Verify(encoded string) (string, error)
}

// UserProvisioningChecker confirms that a JWT subject exists in global users.
type UserProvisioningChecker interface {
	EnsureProvisionedUser(ctx context.Context, actor tenant.UserID) error
}

// TenantAuthorizer verifies that an actor may perform an operation in a tenant.
type TenantAuthorizer interface {
	Require(ctx context.Context, actor tenant.UserID, tenantID tenant.TenantID, permission tenant.Permission) (tenant.Access, error)
}

// JWTGuard verifies a bearer JWT and stores its subject for downstream handlers.
// It is suitable for ordinary authenticated routes that do not require tenant provisioning.
func JWTGuard(verifier TokenVerifier, logger *slog.Logger) fiber.Handler {
	return jwtGuard(verifier, nil, logger, ErrUnauthenticated)
}

// ProvisionedJWTGuard also confirms the JWT subject exists in global users.
// Use it for routes that require a provisioned application user, such as tenant APIs.
func ProvisionedJWTGuard(verifier TokenVerifier, users UserProvisioningChecker, logger *slog.Logger) fiber.Handler {
	return jwtGuard(verifier, users, logger, tenant.ErrUnauthenticated)
}

func jwtGuard(verifier TokenVerifier, users UserProvisioningChecker, logger *slog.Logger, unauthenticated error) fiber.Handler {
	return func(c fiber.Ctx) error {
		header := strings.TrimSpace(c.Get(fiber.HeaderAuthorization))
		scheme, rawToken, hasSep := strings.Cut(header, " ")
		rawToken = strings.TrimSpace(rawToken)
		if !hasSep || !strings.EqualFold(scheme, "Bearer") || rawToken == "" || strings.ContainsAny(rawToken, " \t\r\n") {
			logAuthDenial(c, logger, "missing_or_malformed_bearer")
			return unauthenticated
		}

		subject, err := verifier.Verify(rawToken)
		if err != nil || strings.TrimSpace(subject) == "" {
			logAuthDenial(c, logger, "invalid_token")
			return unauthenticated
		}
		subject = strings.Clone(subject)
		if users != nil {
			ctx, cancel := context.WithTimeout(c.Context(), httputils.RequestTimeout)
			defer cancel()
			if err := users.EnsureProvisionedUser(ctx, tenant.UserID(subject)); err != nil {
				return err
			}
		}
		c.Locals(actorLocalKey{}, subject)
		return c.Next()
	}
}

func logAuthDenial(c fiber.Ctx, logger *slog.Logger, outcome string) {
	if logger == nil {
		return
	}
	wsID := strings.Clone(strings.TrimSpace(c.Params("workspaceID")))
	logger.WarnContext(c.Context(), "tenant authentication denied",
		"correlation_id", strings.Clone(c.Get("X-Request-ID")),
		"actor_id", "",
		"tenant_id", wsID,
		"action", c.Method()+" "+strings.Clone(c.Path()),
		"outcome", outcome,
	)
}

// SubjectFromCtx returns the authenticated subject stored by JWTGuard.
func SubjectFromCtx(c fiber.Ctx) (string, error) {
	subject, ok := c.Locals(actorLocalKey{}).(string)
	if !ok || strings.TrimSpace(subject) == "" {
		return "", ErrUnauthenticated
	}
	return subject, nil
}

// ActorFromCtx returns the authenticated subject as a tenant user ID.
func ActorFromCtx(c fiber.Ctx) (tenant.UserID, error) {
	subject, err := SubjectFromCtx(c)
	if err != nil {
		return "", tenant.ErrUnauthenticated
	}
	return tenant.UserID(subject), nil
}

type tenantAccessLocalKey struct{}

// TenantGuard requires the authenticated actor to hold permission in the
// workspace identified by the workspaceID route parameter.
func TenantGuard(authorizer TenantAuthorizer, permission tenant.Permission) fiber.Handler {
	return func(c fiber.Ctx) error {
		actor, err := ActorFromCtx(c)
		if err != nil {
			return err
		}
		tenantID, err := tenant.ParseTenantID(c.Params("workspaceID"))
		if err != nil {
			return err
		}
		ctx, cancel := context.WithTimeout(c.Context(), httputils.RequestTimeout)
		defer cancel()
		access, err := authorizer.Require(ctx, actor, tenantID, permission)
		if err != nil {
			return err
		}
		if access.ActorID != actor || access.TenantID != tenantID {
			return tenant.ErrPermissionDenied
		}
		c.Locals(tenantAccessLocalKey{}, access)
		return c.Next()
	}
}

// TenantAccessFromCtx returns the access granted by TenantGuard.
func TenantAccessFromCtx(c fiber.Ctx) (tenant.Access, error) {
	access, ok := c.Locals(tenantAccessLocalKey{}).(tenant.Access)
	if !ok || access.ActorID == "" || access.TenantID == "" {
		return tenant.Access{}, tenant.ErrUnauthenticated
	}
	return access, nil
}
