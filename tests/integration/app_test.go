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

	"golang-hexagonal-base/internal/adapters/bootstrap"
	coreports "golang-hexagonal-base/internal/modules/core/ports"
	journalports "golang-hexagonal-base/internal/modules/journal/ports"
	readingports "golang-hexagonal-base/internal/modules/reading_list/ports"
	tenant "golang-hexagonal-base/internal/modules/tenant/domain"
	todoports "golang-hexagonal-base/internal/modules/todo/ports"
)

// The service bundle is PostgreSQL-backed: committed data survives building a
// new App (and a new pool) and every call is workspace scoped.
func TestNewAppPersistsAcrossInstancesAndIsolatesWorkspaces(t *testing.T) {
	env := newIsolatedDB(t, true)
	ctx := t.Context()
	cfg := newTenantConfig(env.RuntimeDSN)

	first, err := bootstrap.NewApp(ctx, cfg, nil)
	if err != nil {
		t.Fatalf("NewApp: %v", err)
	}
	owner, err := first.Users.CreateUser(ctx, coreports.CreateUserInput{Name: "Owner", Email: "owner@example.com"}).Get()
	if err != nil {
		t.Fatal(err)
	}
	other, err := first.Users.CreateUser(ctx, coreports.CreateUserInput{Name: "Other", Email: "other@example.com"}).Get()
	if err != nil {
		t.Fatal(err)
	}
	actor, otherActor := tenant.UserID(owner.ID), tenant.UserID(other.ID)
	ws, err := first.Workspaces.CreateWorkspace(ctx, actor, "Mine").Get()
	if err != nil {
		t.Fatal(err)
	}
	otherWS, err := first.Workspaces.CreateWorkspace(ctx, otherActor, "Theirs").Get()
	if err != nil {
		t.Fatal(err)
	}
	wsID := ws.Workspace.ID

	todo, err := first.Todo.Create(ctx, actor, wsID, todoports.TodoInput{Title: "Buy milk"}).Get()
	if err != nil {
		t.Fatal(err)
	}
	entry, err := first.Journal.Create(ctx, actor, wsID, journalports.EntryInput{Title: "Monday", Body: "Draft"}).Get()
	if err != nil {
		t.Fatal(err)
	}
	item, err := first.ReadingList.Create(ctx, actor, wsID, readingports.ItemInput{Title: "Go", URL: "https://go.dev"}).Get()
	if err != nil {
		t.Fatal(err)
	}
	if err := first.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}

	second, err := bootstrap.NewApp(ctx, cfg, nil)
	if err != nil {
		t.Fatalf("second NewApp: %v", err)
	}
	t.Cleanup(func() { _ = second.Close() })

	if got, err := second.Todo.GetByID(ctx, actor, wsID, todo.ID).Get(); err != nil || got != todo {
		t.Fatalf("todo after restart = (%+v, %v), want %+v", got, err, todo)
	}
	if got, err := second.Journal.GetByID(ctx, actor, wsID, entry.ID).Get(); err != nil || got != entry {
		t.Fatalf("journal after restart = (%+v, %v), want %+v", got, err, entry)
	}
	if got, err := second.ReadingList.GetByID(ctx, actor, wsID, item.ID).Get(); err != nil || got != item {
		t.Fatalf("reading list after restart = (%+v, %v), want %+v", got, err, item)
	}
	if got, err := second.Users.GetUserByID(ctx, owner.ID).Get(); err != nil || got.Email != "owner@example.com" {
		t.Fatalf("user after restart = (%+v, %v)", got, err)
	}

	// Update and delete go through PostgreSQL too.
	if _, err := second.Todo.Update(ctx, actor, wsID, todo.ID, todoports.TodoInput{Title: "Buy milk", Completed: true}).Get(); err != nil {
		t.Fatal(err)
	}
	page, err := second.Todo.List(ctx, actor, wsID, 1, 10).Get()
	if err != nil || page.Count != 1 || !page.Items[0].Completed {
		t.Fatalf("todo list = (%+v, %v)", page, err)
	}
	if _, err := second.Todo.Delete(ctx, actor, wsID, todo.ID).Get(); err != nil {
		t.Fatal(err)
	}

	// The other user cannot reach the first workspace's data in any service,
	// and their own workspace holds none of it.
	if _, err := second.Journal.GetByID(ctx, otherActor, wsID, entry.ID).Get(); err == nil {
		t.Fatal("other user read a journal entry of a workspace they do not belong to")
	}
	if _, err := second.ReadingList.GetByID(ctx, otherActor, otherWS.Workspace.ID, item.ID).Get(); err == nil {
		t.Fatal("reading list item visible in another workspace")
	}
}

func TestNewAppStartupFailures(t *testing.T) {
	ctx := t.Context()
	if _, err := bootstrap.NewApp(ctx, newTenantConfig("postgres://nobody:wrong@127.0.0.1:1/missing?sslmode=disable&connect_timeout=1"), nil); err == nil {
		t.Fatal("NewApp succeeded with an unreachable database")
	}
	unmigrated := newIsolatedDB(t, false)
	if _, err := bootstrap.NewApp(ctx, newTenantConfig(unmigrated.RuntimeDSN), nil); err == nil {
		t.Fatal("NewApp succeeded on an unmigrated database")
	}
	migrated := newIsolatedDB(t, true)
	if _, err := bootstrap.NewApp(ctx, newTenantConfig(migrated.MigratorDSN), nil); err == nil {
		t.Fatal("NewApp succeeded with the table-owner role, which would bypass RLS")
	}
	cfg := newTenantConfig(migrated.RuntimeDSN)
	cfg.RuntimeMode = "legacy"
	if _, err := bootstrap.BuildAPI(ctx, cfg, nil); err == nil {
		t.Fatal("BuildAPI accepted the removed legacy runtime mode")
	}
}

// Resource routes are mounted under the authenticated workspace prefix.
func TestWorkspaceResourceRoutesOverHTTP(t *testing.T) {
	env := newIsolatedDB(t, true)
	seedGlobalUsers(t, env, "u-owner", "u-other")
	app, err := bootstrap.BuildAPI(t.Context(), newTenantConfig(env.RuntimeDSN), nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = app.Shutdown() })
	tok := issueTestToken(t, "u-owner", 15*time.Minute)
	otherTok := issueTestToken(t, "u-other", 15*time.Minute)

	do := func(method, path, token, body string, want int) []byte {
		t.Helper()
		var reader io.Reader
		if body != "" {
			reader = strings.NewReader(body)
		}
		req := httptest.NewRequest(method, path, reader)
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
		raw, _ := io.ReadAll(res.Body)
		if res.StatusCode != want {
			t.Fatalf("%s %s = %d %s, want %d", method, path, res.StatusCode, raw, want)
		}
		return raw
	}
	idOf := func(raw []byte) string {
		t.Helper()
		var env struct {
			Data struct {
				ID string `json:"id"`
			} `json:"data"`
		}
		if err := json.Unmarshal(raw, &env); err != nil || env.Data.ID == "" {
			t.Fatalf("no id in %s (%v)", raw, err)
		}
		return env.Data.ID
	}

	var ws struct {
		Data struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	if err := json.Unmarshal(do(http.MethodPost, "/workspaces", tok, `{"name":"Team"}`, http.StatusCreated), &ws); err != nil {
		t.Fatal(err)
	}
	base := "/workspaces/" + ws.Data.ID

	for _, tc := range []struct {
		name, path, create, update, wantAfterUpdate string
	}{
		{"todos", "/todos", `{"title":"Buy milk"}`, `{"title":"Buy milk","completed":true}`, `"completed":true`},
		{"journal", "/journal-entries", `{"title":"Monday","body":"Draft"}`, `{"title":"Monday","body":"Final"}`, `"body":"Final"`},
		{"reading list", "/reading-list/items", `{"title":"Go","url":"https://go.dev"}`, `{"title":"Go","url":"https://go.dev","read":true}`, `"read":true`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			do(http.MethodGet, base+tc.path, "", "", http.StatusUnauthorized)
			do(http.MethodPost, base+tc.path, tok, `{"title":"   "}`, http.StatusUnprocessableEntity)
			id := idOf(do(http.MethodPost, base+tc.path, tok, tc.create, http.StatusCreated))
			do(http.MethodGet, base+tc.path+"/"+id, tok, "", http.StatusOK)
			if got := do(http.MethodPut, base+tc.path+"/"+id, tok, tc.update, http.StatusOK); !strings.Contains(string(got), tc.wantAfterUpdate) {
				t.Fatalf("update response %s lacks %s", got, tc.wantAfterUpdate)
			}
			if got := do(http.MethodGet, base+tc.path, tok, "", http.StatusOK); !strings.Contains(string(got), `"count":1`) {
				t.Fatalf("list = %s", got)
			}
			// A user outside the workspace learns nothing.
			do(http.MethodGet, base+tc.path+"/"+id, otherTok, "", http.StatusNotFound)
			do(http.MethodDelete, base+tc.path+"/"+id, otherTok, "", http.StatusNotFound)
			do(http.MethodDelete, base+tc.path+"/"+id, tok, "", http.StatusNoContent)
			do(http.MethodGet, base+tc.path+"/"+id, tok, "", http.StatusNotFound)
		})
	}
}
