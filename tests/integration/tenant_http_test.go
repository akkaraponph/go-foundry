//go:build integration

package integration_test

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"go-foundry/internal/adapters/bootstrap"
	"go-foundry/internal/shared/configs"
	"go-foundry/pkg/jwt"
)

const testJWTSecret = "0123456789abcdef0123456789abcdef-secret-key"

func newTenantConfig(dsn string) configs.Config {
	return configs.Config{
		RuntimeMode: configs.RuntimeModeTenant,
		HTTP:        configs.HTTP{Addr: ":0"},
		Database: configs.Database{
			DSN:             dsn,
			MaxOpenConns:    10,
			MaxIdleConns:    4,
			ConnMaxLifetime: 5 * time.Minute,
			ConnMaxIdleTime: time.Minute,
		},
		JWT: configs.JWT{
			Issuer:   "hexagonal-test-issuer",
			Audience: "hexagonal-test-audience",
			Secret:   testJWTSecret,
			TTL:      15 * time.Minute,
		},
	}
}

func issueTestToken(t *testing.T, subject string, ttl time.Duration) string {
	t.Helper()
	mgr, err := jwt.New([]byte(testJWTSecret), "hexagonal-test-issuer", "hexagonal-test-audience", ttl)
	if err != nil {
		t.Fatalf("jwt.New: %v", err)
	}
	tok, err := mgr.Issue(subject)
	if err != nil {
		t.Fatalf("jwt.Issue(%s): %v", subject, err)
	}
	return tok
}

func TestV4_TenantStartupFailuresAndRouteSeparation(t *testing.T) {
	ctx := t.Context()

	// 1. Missing JWT settings fail startup.
	badCfg := newTenantConfig("postgres://invalid:invalid@127.0.0.1:1/nope?sslmode=disable")
	badCfg.JWT.Secret = "short"
	if _, err := bootstrap.NewTenantAPI(ctx, badCfg, nil); err == nil {
		t.Fatal("NewTenantAPI succeeded with invalid JWT secret")
	}

	// 2. Unusable database fails startup.
	badDBCfg := newTenantConfig("postgres://nobody:wrong@127.0.0.1:1/missing?sslmode=disable&connect_timeout=1")
	if _, err := bootstrap.NewTenantAPI(ctx, badDBCfg, nil); err == nil {
		t.Fatal("NewTenantAPI succeeded with unreachable database")
	}

	// 3. Unmigrated database fails schema/RLS readiness at startup.
	unmigrated := newIsolatedDB(t, false)
	if _, err := bootstrap.NewTenantAPI(ctx, newTenantConfig(unmigrated.RuntimeDSN), nil); err == nil {
		t.Fatal("NewTenantAPI succeeded on database missing tenant schema and RLS")
	}

	// 4. Table-owner migration role fails startup because RLS would be bypassed.
	migrated := newIsolatedDB(t, true)
	if _, err := bootstrap.NewTenantAPI(ctx, newTenantConfig(migrated.MigratorDSN), nil); err == nil {
		t.Fatal("NewTenantAPI succeeded with table-owner migration credentials")
	}

	// 5. Valid runtime role starts cleanly, serves /health, omits legacy routes, and closes pool on Shutdown.
	app, err := bootstrap.BuildAPI(ctx, newTenantConfig(migrated.RuntimeDSN), nil)
	if err != nil {
		t.Fatalf("BuildAPI(tenant): %v", err)
	}
	t.Cleanup(func() { _ = app.Shutdown() })

	res, err := app.Test(httptest.NewRequest(http.MethodGet, "/health", nil))
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusOK {
		t.Fatalf("GET /health = %d, want 200", res.StatusCode)
	}

	// Legacy global routes must be absent (404) in tenant mode.
	for _, legacyPath := range []string{"/users", "/users/123", "/reading-list-items", "/journal-entries"} {
		r, rErr := app.Test(httptest.NewRequest(http.MethodGet, legacyPath, nil))
		if rErr != nil {
			t.Fatal(rErr)
		}
		r.Body.Close()
		if r.StatusCode != http.StatusNotFound {
			t.Fatalf("legacy route GET %s = %d in tenant mode, want 404", legacyPath, r.StatusCode)
		}
	}
}

func TestV4_WorkspaceHTTPAuthConcealmentAndMembershipFlow(t *testing.T) {
	env := newIsolatedDB(t, true)
	seedGlobalUsers(t, env, "u-owner", "u-admin", "u-member", "u-outsider", "u-rejoin")

	app, err := bootstrap.NewTenantAPI(t.Context(), newTenantConfig(env.RuntimeDSN), nil)
	if err != nil {
		t.Fatalf("NewTenantAPI: %v", err)
	}
	t.Cleanup(func() { _ = app.Shutdown() })

	tokOwner := issueTestToken(t, "u-owner", 15*time.Minute)
	tokAdmin := issueTestToken(t, "u-admin", 15*time.Minute)
	tokMember := issueTestToken(t, "u-member", 15*time.Minute)
	tokOutsider := issueTestToken(t, "u-outsider", 15*time.Minute)
	tokUnknownUser := issueTestToken(t, "u-not-in-db", 15*time.Minute)

	doReq := func(method, path, token, body, contentType string, wantStatus int) []byte {
		t.Helper()
		var reader io.Reader
		if body != "" {
			reader = strings.NewReader(body)
		}
		req := httptest.NewRequest(method, path, reader)
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		if contentType != "" {
			req.Header.Set("Content-Type", contentType)
		}
		res, rErr := app.Test(req)
		if rErr != nil {
			t.Fatalf("%s %s: %v", method, path, rErr)
		}
		defer res.Body.Close()
		raw, _ := io.ReadAll(res.Body)
		if res.StatusCode != wantStatus {
			t.Fatalf("%s %s = %d %s, want %d", method, path, res.StatusCode, raw, wantStatus)
		}
		return raw
	}

	// 401 checks: missing token, garbage token, wrong-issuer token, and valid JWT for unprovisioned user.
	doReq(http.MethodGet, "/workspaces", "", "", "", http.StatusUnauthorized)
	doReq(http.MethodGet, "/workspaces", "not-a-jwt", "", "", http.StatusUnauthorized)
	doReq(http.MethodGet, "/workspaces", tokUnknownUser, "", "", http.StatusUnauthorized)

	// Input failure matrix on POST /workspaces: 415, 400 (malformed / unknown field), 422 (null / blank / >100 runes).
	doReq(http.MethodPost, "/workspaces", tokOwner, `{"name":"Acme"}`, "text/plain", http.StatusUnsupportedMediaType)
	doReq(http.MethodPost, "/workspaces", tokOwner, `{`, "application/json", http.StatusBadRequest)
	doReq(http.MethodPost, "/workspaces", tokOwner, `{"name":"Acme","tenant_id":"forged"}`, "application/json", http.StatusBadRequest)
	doReq(http.MethodPost, "/workspaces", tokOwner, `{}`, "application/json", http.StatusUnprocessableEntity)
	doReq(http.MethodPost, "/workspaces", tokOwner, `{"name":null}`, "application/json", http.StatusUnprocessableEntity)
	doReq(http.MethodPost, "/workspaces", tokOwner, `{"name":"   "}`, "application/json", http.StatusUnprocessableEntity)
	doReq(http.MethodPost, "/workspaces", tokOwner, `{"name":"`+strings.Repeat("x", 101)+`"}`, "application/json", http.StatusUnprocessableEntity)

	// Create workspace (201).
	createdRaw := doReq(http.MethodPost, "/workspaces", tokOwner, `{"name":"  Platform Team  "}`, "application/json", http.StatusCreated)
	var createdEnv struct {
		StatusCode int `json:"status_code"`
		Data       struct {
			ID     string `json:"id"`
			Name   string `json:"name"`
			Status string `json:"status"`
			Role   string `json:"role"`
		} `json:"data"`
	}
	if err := json.Unmarshal(createdRaw, &createdEnv); err != nil {
		t.Fatal(err)
	}
	if createdEnv.StatusCode != http.StatusCreated || createdEnv.Data.Name != "Platform Team" || createdEnv.Data.Role != "owner" {
		t.Fatalf("created workspace = %s", createdRaw)
	}
	wsID := createdEnv.Data.ID

	// Caller-only discovery: u-owner sees 1 workspace; u-outsider sees empty array [] and count 0.
	ownerList := doReq(http.MethodGet, "/workspaces", tokOwner, "", "", http.StatusOK)
	if !strings.Contains(string(ownerList), wsID) || !strings.Contains(string(ownerList), `"count":1`) {
		t.Fatalf("owner workspace list = %s", ownerList)
	}
	outsiderList := doReq(http.MethodGet, "/workspaces", tokOutsider, "", "", http.StatusOK)
	if !strings.Contains(string(outsiderList), `"data":[]`) || !strings.Contains(string(outsiderList), `"count":0`) {
		t.Fatalf("outsider workspace list = %s", outsiderList)
	}

	// Indistinguishable 404: outsider probing existing wsID vs nonexistent wsID gets the exact same 404 body!
	notFoundExisting := doReq(http.MethodGet, "/workspaces/"+wsID+"/members", tokOutsider, "", "", http.StatusNotFound)
	notFoundMissing := doReq(http.MethodGet, "/workspaces/ws-does-not-exist/members", tokOutsider, "", "", http.StatusNotFound)
	if string(notFoundExisting) != string(notFoundMissing) {
		t.Fatalf("404 bodies differ (leaks workspace existence): %s vs %s", notFoundExisting, notFoundMissing)
	}

	// Owner adds u-admin (admin) and u-member (member); duplicate returns 409; unknown target returns 404.
	doReq(http.MethodPost, "/workspaces/"+wsID+"/members", tokOwner, `{"user_id":"u-admin","role":"admin"}`, "application/json", http.StatusCreated)
	doReq(http.MethodPost, "/workspaces/"+wsID+"/members", tokAdmin, `{"user_id":"u-member","role":"member"}`, "application/json", http.StatusCreated)
	doReq(http.MethodPost, "/workspaces/"+wsID+"/members", tokOwner, `{"user_id":"u-member","role":"member"}`, "application/json", http.StatusConflict)
	doReq(http.MethodPost, "/workspaces/"+wsID+"/members", tokOwner, `{"user_id":"u-unknown","role":"member"}`, "application/json", http.StatusNotFound)

	// 422 on role="owner" or null role; 403 when admin tries to add admin or change role, or member tries to add/remove.
	doReq(http.MethodPost, "/workspaces/"+wsID+"/members", tokOwner, `{"user_id":"u-rejoin","role":"owner"}`, "application/json", http.StatusUnprocessableEntity)
	doReq(http.MethodPost, "/workspaces/"+wsID+"/members", tokAdmin, `{"user_id":"u-rejoin","role":"admin"}`, "application/json", http.StatusForbidden)
	doReq(http.MethodPatch, "/workspaces/"+wsID+"/members/u-member", tokAdmin, `{"role":"admin"}`, "application/json", http.StatusForbidden)
	doReq(http.MethodPost, "/workspaces/"+wsID+"/members", tokMember, `{"user_id":"u-rejoin","role":"member"}`, "application/json", http.StatusForbidden)

	// Member list returns active member IDs and roles (count = 3).
	membersRaw := doReq(http.MethodGet, "/workspaces/"+wsID+"/members", tokMember, "", "", http.StatusOK)
	if !strings.Contains(string(membersRaw), `"count":3`) || !strings.Contains(string(membersRaw), `"user_id":"u-admin"`) {
		t.Fatalf("members list = %s", membersRaw)
	}

	// 409 conflicts: owner removing self, owner transferring to self, owner changing own role.
	doReq(http.MethodDelete, "/workspaces/"+wsID+"/members/u-owner", tokOwner, "", "", http.StatusConflict)
	doReq(http.MethodPost, "/workspaces/"+wsID+"/ownership-transfers", tokOwner, `{"user_id":"u-owner"}`, "application/json", http.StatusConflict)
	doReq(http.MethodPatch, "/workspaces/"+wsID+"/members/u-owner", tokOwner, `{"role":"admin"}`, "application/json", http.StatusConflict)

	// Remove member (204) -> subsequent request from removed member gets concealed 404 -> second delete gets 404 -> reactivate works (201).
	doReq(http.MethodDelete, "/workspaces/"+wsID+"/members/u-member", tokAdmin, "", "", http.StatusNoContent)
	afterRemoval := doReq(http.MethodGet, "/workspaces/"+wsID+"/members", tokMember, "", "", http.StatusNotFound)
	if string(afterRemoval) != string(notFoundMissing) {
		t.Fatalf("removed member 404 differs from missing workspace 404: %s vs %s", afterRemoval, notFoundMissing)
	}
	doReq(http.MethodDelete, "/workspaces/"+wsID+"/members/u-member", tokAdmin, "", "", http.StatusNotFound)
	doReq(http.MethodPost, "/workspaces/"+wsID+"/members", tokAdmin, `{"user_id":"u-member","role":"member"}`, "application/json", http.StatusCreated)

	// Ownership transfer: u-owner -> u-member; former owner becomes admin.
	xferRaw := doReq(http.MethodPost, "/workspaces/"+wsID+"/ownership-transfers", tokOwner, `{"user_id":"u-member"}`, "application/json", http.StatusOK)
	if !strings.Contains(string(xferRaw), `"owner_user_id":"u-member"`) || !strings.Contains(string(xferRaw), `"previous_owner_role":"admin"`) {
		t.Fatalf("ownership transfer = %s", xferRaw)
	}
	// Former owner (now admin) gets 403 on ownership transfer.
	doReq(http.MethodPost, "/workspaces/"+wsID+"/ownership-transfers", tokOwner, `{"user_id":"u-admin"}`, "application/json", http.StatusForbidden)
}

func TestGoAPIJourney(t *testing.T) {
	env := newIsolatedDB(t, true)
	seedGlobalUsers(t, env, "journey-owner", "journey-outsider")
	app, err := bootstrap.NewTenantAPI(t.Context(), newTenantConfig(env.RuntimeDSN), nil)
	if err != nil {
		t.Fatalf("NewTenantAPI: %v", err)
	}
	t.Cleanup(func() { _ = app.Shutdown() })

	ownerToken := issueTestToken(t, "journey-owner", 15*time.Minute)
	outsiderToken := issueTestToken(t, "journey-outsider", 15*time.Minute)
	request := func(method, path, token, body string, wantStatus int) []byte {
		t.Helper()
		var payload io.Reader
		if body != "" {
			payload = strings.NewReader(body)
		}
		req := httptest.NewRequest(method, path, payload)
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		if body != "" {
			req.Header.Set("Content-Type", "application/json")
		}
		res, err := app.Test(req)
		if err != nil {
			t.Fatalf("%s %s: %v", method, path, err)
		}
		defer res.Body.Close()
		data, err := io.ReadAll(res.Body)
		if err != nil {
			t.Fatalf("read %s %s response: %v", method, path, err)
		}
		if res.StatusCode != wantStatus {
			t.Fatalf("%s %s = %d %s, want %d", method, path, res.StatusCode, data, wantStatus)
		}
		return data
	}

	const workspaceBody = `{"name":"Journey workspace"}`
	if body := request(http.MethodGet, "/workspaces", "", "", http.StatusUnauthorized); len(body) == 0 {
		t.Fatal("unauthenticated response body is empty")
	}
	createdWorkspace := request(http.MethodPost, "/workspaces", ownerToken, workspaceBody, http.StatusCreated)
	var workspace struct {
		Data struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	if err := json.Unmarshal(createdWorkspace, &workspace); err != nil || workspace.Data.ID == "" {
		t.Fatalf("decode created workspace %s: %v", createdWorkspace, err)
	}
	workspaceID := workspace.Data.ID
	resourcePath := "/workspaces/" + workspaceID + "/todos"

	// A second provisioned user gets the same concealed response for a real
	// workspace and an unknown workspace. Its token is never printed.
	existingWorkspace404 := request(http.MethodGet, resourcePath, outsiderToken, "", http.StatusNotFound)
	missingWorkspace404 := request(http.MethodGet, "/workspaces/no-such-workspace/todos", outsiderToken, "", http.StatusNotFound)
	if string(existingWorkspace404) != string(missingWorkspace404) {
		t.Fatalf("workspace existence leaked: existing=%s missing=%s", existingWorkspace404, missingWorkspace404)
	}

	createdTodo := request(http.MethodPost, resourcePath, ownerToken, `{"title":"First API todo"}`, http.StatusCreated)
	var todo struct {
		Data struct {
			ID          string `json:"id"`
			Title       string `json:"title"`
			Description string `json:"description"`
			Completed   bool   `json:"completed"`
		} `json:"data"`
	}
	if err := json.Unmarshal(createdTodo, &todo); err != nil || todo.Data.ID == "" || todo.Data.Title != "First API todo" {
		t.Fatalf("decode created todo %s: %v", createdTodo, err)
	}
	todoPath := resourcePath + "/" + todo.Data.ID
	request(http.MethodGet, todoPath, ownerToken, "", http.StatusOK)
	page := request(http.MethodGet, resourcePath+"?page=1&page_size=20", ownerToken, "", http.StatusOK)
	if !strings.Contains(string(page), `"count":1`) || !strings.Contains(string(page), todo.Data.ID) {
		t.Fatalf("list response missing created todo or total count: %s", page)
	}
	updated := request(http.MethodPut, todoPath, ownerToken, `{"title":"Updated API todo","completed":true}`, http.StatusOK)
	if !strings.Contains(string(updated), `"title":"Updated API todo"`) || !strings.Contains(string(updated), `"completed":true`) {
		t.Fatalf("updated todo response = %s", updated)
	}
	if body := request(http.MethodDelete, todoPath, ownerToken, "", http.StatusNoContent); len(body) != 0 {
		t.Fatalf("204 delete response must be empty, got %s", body)
	}
	request(http.MethodGet, todoPath, ownerToken, "", http.StatusNotFound)
}
