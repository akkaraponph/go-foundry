package handlers_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	middlewares "go-foundry/internal/adapters/http/middlewares"
	coredomain "go-foundry/internal/modules/core/domain"
	coreports "go-foundry/internal/modules/core/ports"
	tenantdomain "go-foundry/internal/modules/tenant/domain"
	"go-foundry/internal/modules/todo/adapters/handlers"
	"go-foundry/internal/modules/todo/ports"
	"go-foundry/internal/platform/httpresponse"
	apperrors "go-foundry/internal/shared/errors"

	"github.com/gofiber/fiber/v3"
	"github.com/samber/mo"
)

type stubVerifier map[string]string

func (v stubVerifier) Verify(tok string) (string, error) {
	sub, ok := v[tok]
	if !ok {
		return "", tenantdomain.ErrUnauthenticated
	}
	return sub, nil
}

type stubAuthorizer struct {
	allowTenant coreports.TenantID
}

func (a stubAuthorizer) EnsureProvisionedUser(_ context.Context, _ coreports.UserID) error {
	return nil
}

func (a stubAuthorizer) Require(_ context.Context, actor coreports.UserID, tenantID coreports.TenantID, _ coreports.Permission) (coreports.Access, error) {
	if tenantID != a.allowTenant {
		return coreports.Access{}, tenantdomain.ErrWorkspaceNotFound
	}
	return coreports.Access{TenantID: tenantID, ActorID: actor}, nil
}

type spyTodoService struct {
	lastActor    coreports.UserID
	lastTenantID coreports.TenantID
	lastInput    ports.TodoInput
	lastFilter   ports.TodoFilter
	lastPage     int
	lastPageSize int
	err          error
}

func (s *spyTodoService) Create(_ context.Context, actor coreports.UserID, tenantID coreports.TenantID, input ports.TodoInput) mo.Result[coredomain.Todo] {
	s.lastActor = actor
	s.lastTenantID = tenantID
	s.lastInput = input
	if s.err != nil {
		return mo.Err[coredomain.Todo](s.err)
	}
	return mo.Ok(coredomain.Todo{
		ID:          "td-1",
		Title:       input.Title,
		Description: input.Description,
		Completed:   input.Completed,
		AssigneeID:  input.AssigneeID,
		DueAt:       input.DueAt,
		CreatedAt:   time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC),
	})
}

func (s *spyTodoService) GetByID(_ context.Context, _ coreports.UserID, _ coreports.TenantID, id string) mo.Result[coredomain.Todo] {
	if s.err != nil {
		return mo.Err[coredomain.Todo](s.err)
	}
	return mo.Ok(coredomain.Todo{ID: id, Title: "existing", CreatedAt: time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)})
}

func (s *spyTodoService) List(ctx context.Context, actor coreports.UserID, tenantID coreports.TenantID, page, pageSize int) mo.Result[ports.TodoPage] {
	return s.ListFiltered(ctx, actor, tenantID, ports.TodoFilter{}, page, pageSize)
}

func (s *spyTodoService) ListFiltered(_ context.Context, actor coreports.UserID, tenantID coreports.TenantID, filter ports.TodoFilter, page, pageSize int) mo.Result[ports.TodoPage] {
	s.lastActor = actor
	s.lastTenantID = tenantID
	s.lastFilter = filter
	s.lastPage = page
	s.lastPageSize = pageSize
	if s.err != nil {
		return mo.Err[ports.TodoPage](s.err)
	}
	return mo.Ok(ports.TodoPage{Items: nil, Count: 0})
}

func (s *spyTodoService) Update(_ context.Context, actor coreports.UserID, tenantID coreports.TenantID, id string, input ports.TodoInput) mo.Result[coredomain.Todo] {
	s.lastActor = actor
	s.lastTenantID = tenantID
	s.lastInput = input
	if s.err != nil {
		return mo.Err[coredomain.Todo](s.err)
	}
	return mo.Ok(coredomain.Todo{
		ID:          id,
		Title:       input.Title,
		Description: input.Description,
		Completed:   input.Completed,
		AssigneeID:  input.AssigneeID,
		DueAt:       input.DueAt,
		CreatedAt:   time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC),
	})
}

func (s *spyTodoService) Delete(_ context.Context, _ coreports.UserID, _ coreports.TenantID, _ string) mo.Result[struct{}] {
	if s.err != nil {
		return mo.Err[struct{}](s.err)
	}
	return mo.Ok(struct{}{})
}

func newTestTodoApp(t *testing.T, actor coreports.UserID, auth stubAuthorizer, svc ports.TenantTodoService) *fiber.App {
	t.Helper()
	app := fiber.New(fiber.Config{
		ErrorHandler: func(c fiber.Ctx, err error) error {
			status, msg, _ := httpresponse.ErrorStatus(err)
			return httpresponse.Error(c, status, msg)
		},
	})
	app.Use("/workspaces", middlewares.ProvisionedJWTGuard(stubVerifier{"test-token": string(actor)}, auth, nil))
	handlers.RegisterTenantRoutes(app, handlers.NewTodoHandler(auth, svc))
	t.Cleanup(func() { _ = app.Shutdown() })
	return app
}

func doTodoRequest(t *testing.T, app *fiber.App, method, path, body string) (int, []byte) {
	t.Helper()
	var r io.Reader
	if body != "" {
		r = strings.NewReader(body)
	}
	req := httptest.NewRequest(method, path, r)
	req.Header.Set("Authorization", "Bearer test-token")
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	res, err := app.Test(req)
	if err != nil {
		t.Fatalf("%s %s: %v", method, path, err)
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(res.Body)
	return res.StatusCode, raw
}

func TestTodoHandlerCreateAndUpdateAssigneeAndDueDate(t *testing.T) {
	svc := &spyTodoService{}
	app := newTestTodoApp(t, "u-actor", stubAuthorizer{allowTenant: "ws-1"}, svc)

	// Omitted assignee_id and due_at preserve existing behavior and serialize as null.
	code, raw := doTodoRequest(t, app, http.MethodPost, "/workspaces/ws-1/todos", `{"title":"Plain todo"}`)
	if code != http.StatusCreated {
		t.Fatalf("POST plain = %d %s, want 201", code, raw)
	}
	if svc.lastActor != "u-actor" || svc.lastTenantID != "ws-1" || svc.lastInput.AssigneeID != nil || svc.lastInput.DueAt != nil {
		t.Fatalf("unexpected service call: actor=%q tenant=%q input=%+v", svc.lastActor, svc.lastTenantID, svc.lastInput)
	}
	var env struct {
		Data map[string]any `json:"data"`
	}
	if err := json.Unmarshal(raw, &env); err != nil {
		t.Fatal(err)
	}
	if val, ok := env.Data["assignee_id"]; !ok || val != nil {
		t.Fatalf("assignee_id in response = (%v, exists=%t), want explicit null", val, ok)
	}
	if val, ok := env.Data["due_at"]; !ok || val != nil {
		t.Fatalf("due_at in response = (%v, exists=%t), want explicit null", val, ok)
	}

	// Valid assignee_id + timezone-offset due_at normalized to UTC.
	code, raw = doTodoRequest(t, app, http.MethodPost, "/workspaces/ws-1/todos", `{
		"title": "Assigned todo",
		"assignee_id": "  u-member  ",
		"due_at": "2026-12-31T18:00:00+07:00"
	}`)
	if code != http.StatusCreated {
		t.Fatalf("POST assigned = %d %s, want 201", code, raw)
	}
	if svc.lastInput.AssigneeID == nil || *svc.lastInput.AssigneeID != "u-member" {
		t.Fatalf("AssigneeID = %v, want u-member", svc.lastInput.AssigneeID)
	}
	wantDue := time.Date(2026, 12, 31, 11, 0, 0, 0, time.UTC)
	if svc.lastInput.DueAt == nil || !svc.lastInput.DueAt.Equal(wantDue) {
		t.Fatalf("DueAt = %v, want %v", svc.lastInput.DueAt, wantDue)
	}
	if !strings.Contains(string(raw), `"assignee_id":"u-member"`) || !strings.Contains(string(raw), `"due_at":"2026-12-31T11:00:00Z"`) {
		t.Fatalf("response missing normalized fields: %s", raw)
	}

	// PUT with explicit nulls clears assignee_id and due_at.
	code, _ = doTodoRequest(t, app, http.MethodPut, "/workspaces/ws-1/todos/td-1", `{"title":"Cleared","assignee_id":null,"due_at":null}`)
	if code != http.StatusOK || svc.lastInput.AssigneeID != nil || svc.lastInput.DueAt != nil {
		t.Fatalf("PUT clear = %d, input=%+v", code, svc.lastInput)
	}

	// Forged tenant_id / actor_id rejected with 400.
	for _, body := range []string{
		`{"title":"x","tenant_id":"ws-2"}`,
		`{"title":"x","actor_id":"u-other"}`,
		`{"title":"x","assignee_id":123}`,
		`{"title":"x","due_at":123}`,
	} {
		code, raw = doTodoRequest(t, app, http.MethodPost, "/workspaces/ws-1/todos", body)
		if code != http.StatusBadRequest {
			t.Fatalf("POST %s = %d %s, want 400", body, code, raw)
		}
	}

	// Invalid assignee_id / due_at strings rejected with 422 for authorized callers.
	for _, body := range []string{
		`{"title":"x","assignee_id":"   "}`,
		`{"title":"x","due_at":""}`,
		`{"title":"x","due_at":"2026-12-31"}`,
		`{"title":"x","due_at":"not-a-timestamp"}`,
	} {
		code, raw = doTodoRequest(t, app, http.MethodPost, "/workspaces/ws-1/todos", body)
		if code != http.StatusUnprocessableEntity {
			t.Fatalf("POST %s = %d %s, want 422", body, code, raw)
		}
	}

	// Unauthorized workspace with invalid assignee_id/due_at still conceals workspace with 404.
	code, raw = doTodoRequest(t, app, http.MethodPost, "/workspaces/ws-secret/todos", `{"title":"x","due_at":"bad"}`)
	if code != http.StatusNotFound {
		t.Fatalf("POST unauthorized invalid due_at = %d %s, want 404", code, raw)
	}
}

func TestTodoHandlerListFiltersAndValidation(t *testing.T) {
	svc := &spyTodoService{}
	app := newTestTodoApp(t, "u-actor", stubAuthorizer{allowTenant: "ws-1"}, svc)

	// Valid combined filter query.
	code, raw := doTodoRequest(
		t,
		app,
		http.MethodGet,
		"/workspaces/ws-1/todos?page=2&page_size=15&assignee_id=u-member&completed=false&due_after=2026-12-01T00:00:00Z&due_before=2026-12-31T23:59:59Z&has_due_date=true",
		"",
	)
	if code != http.StatusOK {
		t.Fatalf("GET filtered = %d %s, want 200", code, raw)
	}
	if svc.lastPage != 2 || svc.lastPageSize != 15 {
		t.Fatalf("pagination = (%d, %d), want (2, 15)", svc.lastPage, svc.lastPageSize)
	}
	if svc.lastFilter.AssigneeID == nil || *svc.lastFilter.AssigneeID != "u-member" {
		t.Fatalf("AssigneeID filter = %v, want u-member", svc.lastFilter.AssigneeID)
	}
	if svc.lastFilter.Completed == nil || *svc.lastFilter.Completed != false {
		t.Fatalf("Completed filter = %v, want false", svc.lastFilter.Completed)
	}
	if svc.lastFilter.HasDueDate == nil || !*svc.lastFilter.HasDueDate {
		t.Fatalf("HasDueDate filter = %v, want true", svc.lastFilter.HasDueDate)
	}
	if svc.lastFilter.DueAfter == nil || svc.lastFilter.DueBefore == nil {
		t.Fatalf("due range missing: %+v", svc.lastFilter)
	}

	// Invalid & contradictory query parameters must return 400.
	badQueries := []string{
		"?unknown=1",
		"?assignee_id=",
		"?assignee_id=%20%20",
		"?unassigned=1",
		"?completed=yes",
		"?has_due_date=0",
		"?due_before=2026-12-31",
		"?due_after=not-a-date",
		"?assignee_id=u-1&unassigned=true",
		"?has_due_date=false&due_before=2026-12-31T00:00:00Z",
		"?has_due_date=false&due_after=2026-12-01T00:00:00Z",
		"?due_after=2026-12-31T00:00:00Z&due_before=2026-12-01T00:00:00Z",
	}
	for _, q := range badQueries {
		code, raw = doTodoRequest(t, app, http.MethodGet, "/workspaces/ws-1/todos"+q, "")
		if code != http.StatusBadRequest {
			t.Fatalf("GET %s = %d %s, want 400", q, code, raw)
		}
	}

	// Service error mapping: non-member assignee -> 422, not found -> 404, internal error -> 500 without leaking details.
	svc.err = apperrors.Invalid("todo.assignee_not_member", "assignee must be an active workspace member")
	code, raw = doTodoRequest(t, app, http.MethodPut, "/workspaces/ws-1/todos/td-1", `{"title":"x","assignee_id":"u-outsider"}`)
	if code != http.StatusUnprocessableEntity || !strings.Contains(string(raw), "assignee must be an active workspace member") {
		t.Fatalf("PUT non-member = %d %s, want 422", code, raw)
	}

	svc.err = apperrors.NotFound("todo.not_found", "todo not found")
	for _, tc := range []struct {
		method string
		path   string
		body   string
	}{
		{http.MethodGet, "/workspaces/ws-1/todos/missing", ""},
		{http.MethodPut, "/workspaces/ws-1/todos/missing", `{"title":"x"}`},
		{http.MethodDelete, "/workspaces/ws-1/todos/missing", ""},
	} {
		code, raw = doTodoRequest(t, app, tc.method, tc.path, tc.body)
		if code != http.StatusNotFound {
			t.Fatalf("%s %s = %d %s, want 404", tc.method, tc.path, code, raw)
		}
	}

	svc.err = errors.New("sql: sensitive db detail")
	code, raw = doTodoRequest(t, app, http.MethodGet, "/workspaces/ws-1/todos", "")
	if code != http.StatusInternalServerError || strings.Contains(string(raw), "sensitive") {
		t.Fatalf("GET internal err = %d %s, want 500 without details", code, raw)
	}
}

func TestTodoHandlerOrganizationFieldsAndFilters(t *testing.T) {
	svc := &spyTodoService{}
	app := newTestTodoApp(t, "u-actor", stubAuthorizer{allowTenant: "ws-1"}, svc)

	path := "/workspaces/ws-1/todos/td-1"
	code, body := doTodoRequest(t, app, http.MethodPut, path, `{"title":"x","project_id":" p-1 ","milestone_id":null}`)
	if code != http.StatusOK || svc.lastInput.ProjectID == nil || *svc.lastInput.ProjectID != "p-1" ||
		!svc.lastInput.ProjectIDSet || !svc.lastInput.MilestoneIDSet || svc.lastInput.MilestoneID != nil {
		t.Fatalf("PUT explicit assignment = %d %s, input %+v", code, body, svc.lastInput)
	}
	code, body = doTodoRequest(t, app, http.MethodPut, path, `{"title":"x"}`)
	if code != http.StatusOK || svc.lastInput.ProjectIDSet || svc.lastInput.MilestoneIDSet {
		t.Fatalf("PUT omitted assignment = %d %s, input %+v", code, body, svc.lastInput)
	}
	for _, field := range []string{"project_id", "milestone_id"} {
		code, body = doTodoRequest(t, app, http.MethodPut, path, `{"title":"x","`+field+`":" "}`)
		if code != http.StatusUnprocessableEntity {
			t.Fatalf("PUT blank %s = %d %s; want 422", field, code, body)
		}
	}

	code, body = doTodoRequest(t, app, http.MethodGet, "/workspaces/ws-1/todos?label_id=%20l-1&project_id=p-1&milestone_id=m-1&completed=false&page=2&page_size=1", "")
	filter := svc.lastFilter
	if code != http.StatusOK || filter.LabelID == nil || *filter.LabelID != "l-1" ||
		filter.ProjectID == nil || *filter.ProjectID != "p-1" || filter.MilestoneID == nil || *filter.MilestoneID != "m-1" ||
		filter.Completed == nil || *filter.Completed || svc.lastPage != 2 || svc.lastPageSize != 1 {
		t.Fatalf("GET composed filter = %d %s; filter %+v", code, body, filter)
	}
}
