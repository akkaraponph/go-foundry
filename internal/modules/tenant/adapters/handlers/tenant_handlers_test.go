package handlers_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	middlewares "go-foundry/internal/adapters/http/middlewares"
	httputils "go-foundry/internal/adapters/http/utils"
	"go-foundry/internal/modules/tenant/adapters/handlers"
	domain "go-foundry/internal/modules/tenant/domain"
	"go-foundry/internal/modules/tenant/ports"
	"go-foundry/internal/platform/httpresponse"

	"github.com/gofiber/fiber/v3"
	"github.com/samber/mo"
)

type stubVerifier map[string]string

func (v stubVerifier) Verify(tok string) (string, error) {
	sub, ok := v[tok]
	if !ok {
		return "", domain.ErrUnauthenticated
	}
	return sub, nil
}

type stubWorkspaceService struct {
	users map[domain.UserID]bool
}

func (s *stubWorkspaceService) EnsureProvisionedUser(_ context.Context, actor domain.UserID) error {
	if !s.users[actor] {
		return domain.ErrUnauthenticated
	}
	return nil
}

func (s *stubWorkspaceService) Require(_ context.Context, actor domain.UserID, tid domain.TenantID, _ domain.Permission) (domain.Access, error) {
	if tid != "ws-1" || actor == "u-outsider" {
		return domain.Access{}, domain.ErrWorkspaceNotFound
	}
	return domain.Access{TenantID: tid, ActorID: actor}, nil
}

func (s *stubWorkspaceService) CreateWorkspace(_ context.Context, actor domain.UserID, name string) mo.Result[domain.WorkspaceMembership] {
	ws, err := domain.NewWorkspace("ws-1", name, time.Date(2026, 12, 3, 0, 0, 0, 0, time.UTC))
	if err != nil {
		return mo.Err[domain.WorkspaceMembership](err)
	}
	_ = actor
	return mo.Ok(domain.WorkspaceMembership{Workspace: ws, Role: domain.RoleOwner})
}

func (s *stubWorkspaceService) ListWorkspaces(_ context.Context, _ domain.UserID, _, _ int) mo.Result[ports.WorkspaceListPage] {
	return mo.Ok(ports.WorkspaceListPage{Items: nil, Count: 0})
}

func (s *stubWorkspaceService) ListMembers(_ context.Context, actor domain.UserID, tid domain.TenantID, _, _ int) mo.Result[ports.MemberListPage] {
	if _, err := s.Require(context.Background(), actor, tid, domain.PermissionMembersRead); err != nil {
		return mo.Err[ports.MemberListPage](err)
	}
	return mo.Ok(ports.MemberListPage{Items: []domain.Membership{}, Count: 0})
}

func (s *stubWorkspaceService) AddMember(_ context.Context, _ domain.UserID, _ domain.TenantID, _ ports.AddMemberInput) mo.Result[domain.Membership] {
	return mo.Err[domain.Membership](domain.ErrPermissionDenied)
}

func (s *stubWorkspaceService) ChangeMemberRole(_ context.Context, _ domain.UserID, _ domain.TenantID, _ domain.UserID, _ string) mo.Result[domain.Membership] {
	return mo.Err[domain.Membership](domain.ErrOwnerRoleConflict)
}

func (s *stubWorkspaceService) RemoveMember(_ context.Context, _ domain.UserID, _ domain.TenantID, _ domain.UserID) mo.Result[struct{}] {
	return mo.Ok(struct{}{})
}

func (s *stubWorkspaceService) TransferOwnership(_ context.Context, _ domain.UserID, _ domain.TenantID, _ domain.UserID) mo.Result[domain.OwnershipTransfer] {
	return mo.Err[domain.OwnershipTransfer](domain.ErrSelfTransferConflict)
}

func TestHandler_StatusMappingAndCorrelationHeader(t *testing.T) {
	svc := &stubWorkspaceService{users: map[domain.UserID]bool{"u-owner": true, "u-outsider": true}}
	verifier := stubVerifier{"tok-owner": "u-owner", "tok-outsider": "u-outsider", "tok-ghost": "u-ghost"}

	app := fiber.New(fiber.Config{
		ErrorHandler: func(c fiber.Ctx, err error) error {
			status, msg, _ := httpresponse.ErrorStatus(err)
			return httpresponse.Error(c, status, msg)
		},
	})
	app.Use(httputils.CorrelationMiddleware())
	app.Use("/workspaces", middlewares.ProvisionedJWTGuard(verifier, svc, nil))
	handlers.RegisterRoutes(app, handlers.NewWorkspaceHandler(svc))

	tests := []struct {
		name        string
		method      string
		path        string
		token       string
		contentType string
		body        string
		wantStatus  int
	}{
		{"missing bearer", http.MethodGet, "/workspaces", "", "", "", http.StatusUnauthorized},
		{"unprovisioned subject", http.MethodGet, "/workspaces", "tok-ghost", "", "", http.StatusUnauthorized},
		{"unsupported media type", http.MethodPost, "/workspaces", "tok-owner", "text/plain", `{}`, http.StatusUnsupportedMediaType},
		{"unknown json field", http.MethodPost, "/workspaces", "tok-owner", "application/json", `{"name":"A","extra":1}`, http.StatusBadRequest},
		{"null required name", http.MethodPost, "/workspaces", "tok-owner", "application/json", `{"name":null}`, http.StatusUnprocessableEntity},
		{"create 201", http.MethodPost, "/workspaces", "tok-owner", "application/json", `{"name":"Acme"}`, http.StatusCreated},
		{"list empty 200", http.MethodGet, "/workspaces", "tok-owner", "", "", http.StatusOK},
		{"invalid page query", http.MethodGet, "/workspaces?page=0", "tok-owner", "", "", http.StatusBadRequest},
		{"unknown query param", http.MethodGet, "/workspaces?foo=bar", "tok-owner", "", "", http.StatusBadRequest},
		{"concealed 404 for outsider", http.MethodGet, "/workspaces/ws-1/members", "tok-outsider", "", "", http.StatusNotFound},
		{"403 forbidden", http.MethodPost, "/workspaces/ws-1/members", "tok-owner", "application/json", `{"user_id":"u2","role":"member"}`, http.StatusForbidden},
		{"409 conflict", http.MethodPatch, "/workspaces/ws-1/members/u-owner", "tok-owner", "application/json", `{"role":"admin"}`, http.StatusConflict},
		{"delete 204", http.MethodDelete, "/workspaces/ws-1/members/u2", "tok-owner", "", "", http.StatusNoContent},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := httptest.NewRequest(tt.method, tt.path, strings.NewReader(tt.body))
			req.Header.Set("X-Request-ID", "corr-123")
			if tt.token != "" {
				req.Header.Set("Authorization", "Bearer "+tt.token)
			}
			if tt.contentType != "" {
				req.Header.Set("Content-Type", tt.contentType)
			}
			res, err := app.Test(req)
			if err != nil {
				t.Fatal(err)
			}
			defer res.Body.Close()
			if res.StatusCode != tt.wantStatus {
				t.Fatalf("status = %d, want %d", res.StatusCode, tt.wantStatus)
			}
			if got := res.Header.Get("X-Request-ID"); got != "corr-123" {
				t.Fatalf("X-Request-ID = %q, want corr-123", got)
			}
		})
	}
}
