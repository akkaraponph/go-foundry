package middlewares

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	tenant "go-foundry/internal/modules/tenant/domain"
	"go-foundry/internal/platform/httpresponse"

	"github.com/gofiber/fiber/v3"
)

type testVerifier map[string]string

func (v testVerifier) Verify(token string) (string, error) {
	subject, ok := v[token]
	if !ok {
		return "", tenant.ErrUnauthenticated
	}
	return subject, nil
}

type testProvisioningChecker struct {
	allowed tenant.UserID
}

func (c testProvisioningChecker) EnsureProvisionedUser(_ context.Context, actor tenant.UserID) error {
	if actor != c.allowed {
		return tenant.ErrUnauthenticated
	}
	return nil
}

type testTenantAuthorizer struct {
	permission tenant.Permission
	deny       bool
}

func (a testTenantAuthorizer) Require(_ context.Context, actor tenant.UserID, tenantID tenant.TenantID, permission tenant.Permission) (tenant.Access, error) {
	if a.deny {
		return tenant.Access{}, tenant.ErrPermissionDenied
	}
	if permission != a.permission {
		return tenant.Access{}, tenant.ErrInvalidPermission
	}
	return tenant.Access{ActorID: actor, TenantID: tenantID}, nil
}

func TestProvisionedJWTGuard(t *testing.T) {
	app := fiber.New(fiber.Config{
		ErrorHandler: func(c fiber.Ctx, err error) error {
			status, message, _ := httpresponse.ErrorStatus(err)
			return httpresponse.Error(c, status, message)
		},
	})
	app.Use(ProvisionedJWTGuard(testVerifier{"valid": "user-1", "unknown-user": "user-2"}, testProvisioningChecker{allowed: "user-1"}, nil))
	app.Get("/protected", func(c fiber.Ctx) error {
		actor, err := ActorFromCtx(c)
		if err != nil {
			return err
		}
		return c.SendString(string(actor))
	})

	tests := []struct {
		name       string
		authorize  string
		wantStatus int
		wantBody   string
	}{
		{name: "missing header", wantStatus: http.StatusUnauthorized},
		{name: "wrong scheme", authorize: "Basic valid", wantStatus: http.StatusUnauthorized},
		{name: "empty bearer", authorize: "Bearer", wantStatus: http.StatusUnauthorized},
		{name: "multiple token values", authorize: "Bearer valid extra", wantStatus: http.StatusUnauthorized},
		{name: "invalid token", authorize: "Bearer invalid", wantStatus: http.StatusUnauthorized},
		{name: "unprovisioned subject", authorize: "Bearer unknown-user", wantStatus: http.StatusUnauthorized},
		{name: "valid token", authorize: "Bearer valid", wantStatus: http.StatusOK, wantBody: "user-1"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "/protected", nil)
			if tt.authorize != "" {
				req.Header.Set("Authorization", tt.authorize)
			}
			res, err := app.Test(req)
			if err != nil {
				t.Fatal(err)
			}
			defer res.Body.Close()
			if res.StatusCode != tt.wantStatus {
				t.Fatalf("status = %d, want %d", res.StatusCode, tt.wantStatus)
			}
			if tt.wantBody != "" {
				body, err := io.ReadAll(res.Body)
				if err != nil {
					t.Fatal(err)
				}
				if string(body) != tt.wantBody {
					t.Fatalf("body = %q, want %q", body, tt.wantBody)
				}
			}
		})
	}
}

func TestJWTGuardForOrdinaryRoutes(t *testing.T) {
	app := fiber.New(fiber.Config{
		ErrorHandler: func(c fiber.Ctx, err error) error {
			status, message, _ := httpresponse.ErrorStatus(err)
			return httpresponse.Error(c, status, message)
		},
	})
	app.Use(JWTGuard(testVerifier{"valid": "user-1", "unprovisioned": "user-2"}, nil))
	app.Get("/protected", func(c fiber.Ctx) error {
		subject, err := SubjectFromCtx(c)
		if err != nil {
			return err
		}
		return c.SendString(subject)
	})

	for _, tt := range []struct {
		name       string
		authorize  string
		wantStatus int
		wantBody   string
	}{
		{name: "missing token", wantStatus: http.StatusUnauthorized},
		{name: "invalid token", authorize: "Bearer invalid", wantStatus: http.StatusUnauthorized},
		{name: "valid subject without provisioning", authorize: "Bearer unprovisioned", wantStatus: http.StatusOK, wantBody: "user-2"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "/protected", nil)
			if tt.authorize != "" {
				req.Header.Set("Authorization", tt.authorize)
			}
			res, err := app.Test(req)
			if err != nil {
				t.Fatal(err)
			}
			defer res.Body.Close()
			if res.StatusCode != tt.wantStatus {
				t.Fatalf("status = %d, want %d", res.StatusCode, tt.wantStatus)
			}
			if tt.wantBody != "" {
				body, err := io.ReadAll(res.Body)
				if err != nil {
					t.Fatal(err)
				}
				if string(body) != tt.wantBody {
					t.Fatalf("body = %q, want %q", body, tt.wantBody)
				}
			}
		})
	}
}

func TestTenantGuard(t *testing.T) {
	newApp := func(authorizer TenantAuthorizer) *fiber.App {
		app := fiber.New(fiber.Config{
			ErrorHandler: func(c fiber.Ctx, err error) error {
				status, message, _ := httpresponse.ErrorStatus(err)
				return httpresponse.Error(c, status, message)
			},
		})
		app.Get("/workspaces/:workspaceID/todos",
			ProvisionedJWTGuard(testVerifier{"valid": "user-1"}, testProvisioningChecker{allowed: "user-1"}, nil),
			TenantGuard(authorizer, tenant.PermissionResourcesRead),
			func(c fiber.Ctx) error {
				access, err := TenantAccessFromCtx(c)
				if err != nil {
					return err
				}
				return c.SendString(string(access.ActorID) + ":" + string(access.TenantID))
			},
		)
		return app
	}

	tests := []struct {
		name       string
		token      string
		workspace  string
		authorizer TenantAuthorizer
		wantStatus int
		wantBody   string
	}{
		{name: "unauthenticated", workspace: "ws-1", authorizer: testTenantAuthorizer{permission: tenant.PermissionResourcesRead}, wantStatus: http.StatusUnauthorized},
		{name: "denied", token: "valid", workspace: "ws-1", authorizer: testTenantAuthorizer{deny: true}, wantStatus: http.StatusForbidden},
		{name: "allowed", token: "valid", workspace: "ws-1", authorizer: testTenantAuthorizer{permission: tenant.PermissionResourcesRead}, wantStatus: http.StatusOK, wantBody: "user-1:ws-1"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			app := newApp(tt.authorizer)
			req := httptest.NewRequest(http.MethodGet, "/workspaces/"+tt.workspace+"/todos", nil)
			if tt.token != "" {
				req.Header.Set("Authorization", "Bearer "+tt.token)
			}
			res, err := app.Test(req)
			if err != nil {
				t.Fatal(err)
			}
			defer res.Body.Close()
			if res.StatusCode != tt.wantStatus {
				t.Fatalf("status = %d, want %d", res.StatusCode, tt.wantStatus)
			}
			if tt.wantBody != "" {
				body, err := io.ReadAll(res.Body)
				if err != nil {
					t.Fatal(err)
				}
				if string(body) != tt.wantBody {
					t.Fatalf("body = %q, want %q", body, tt.wantBody)
				}
			}
		})
	}
}
