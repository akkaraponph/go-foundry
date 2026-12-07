//go:build integration

package integration_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"go-foundry/internal/adapters/bootstrap"
	tenantpg "go-foundry/internal/modules/tenant/adapters/repository"
	tenantports "go-foundry/internal/modules/tenant/ports"
	tenantservices "go-foundry/internal/modules/tenant/services"
	todopg "go-foundry/internal/modules/todo/adapters/repositories"
	todoports "go-foundry/internal/modules/todo/ports"
	todoservices "go-foundry/internal/modules/todo/services"
	"go-foundry/internal/platform/database"
	"go-foundry/internal/platform/database/migrations"
	"go-foundry/internal/platform/database/store"
	apperrors "go-foundry/internal/shared/errors"
)

func strPtr(s string) *string        { return &s }
func boolPtr(b bool) *bool           { return &b }
func timePtr(t time.Time) *time.Time { return &t }

func TestTodoAssignmentMembershipRemovalAndCrossWorkspaceIsolation(t *testing.T) {
	env := newIsolatedDB(t, true)
	ctx := t.Context()
	seedGlobalUsers(t, env, "u-owner-a", "u-member", "u-owner-b", "u-outsider")

	uow := store.NewUnitOfWork(env.RuntimeDB)
	todoRepo := todopg.NewTodoRepository(uow)
	workspaces := tenantservices.NewWorkspaceApplicationServiceWithCleanup(
		tenantpg.NewWorkspaceRepository(uow), uow, todoRepo,
	)
	todos := todoservices.NewTodoService(workspaces, uow, todoRepo)

	wsA, err := workspaces.CreateWorkspace(ctx, "u-owner-a", "Workspace A").Get()
	if err != nil {
		t.Fatalf("create wsA: %v", err)
	}
	wsB, err := workspaces.CreateWorkspace(ctx, "u-owner-b", "Workspace B").Get()
	if err != nil {
		t.Fatalf("create wsB: %v", err)
	}
	// u-member is active in BOTH wsA and wsB.
	if _, err := workspaces.AddMember(ctx, "u-owner-a", wsA.Workspace.ID, tenantports.AddMemberInput{
		TargetUserID: "u-member", Role: "member",
	}).Get(); err != nil {
		t.Fatalf("add u-member to wsA: %v", err)
	}
	if _, err := workspaces.AddMember(ctx, "u-owner-b", wsB.Workspace.ID, tenantports.AddMemberInput{
		TargetUserID: "u-member", Role: "member",
	}).Get(); err != nil {
		t.Fatalf("add u-member to wsB: %v", err)
	}

	due := time.Date(2026, 12, 20, 15, 30, 0, 0, time.UTC)

	// Assigning to an active workspace member succeeds.
	todoA, err := todos.Create(ctx, "u-owner-a", wsA.Workspace.ID, todoports.TodoInput{
		Title:      "Task in A",
		AssigneeID: strPtr("u-member"),
		DueAt:      timePtr(due),
	}).Get()
	if err != nil {
		t.Fatalf("Create assigned todo in wsA: %v", err)
	}
	if todoA.AssigneeID == nil || *todoA.AssigneeID != "u-member" {
		t.Fatalf("todoA.AssigneeID = %v, want u-member", todoA.AssigneeID)
	}
	if todoA.DueAt == nil || !todoA.DueAt.Equal(due) {
		t.Fatalf("todoA.DueAt = %v, want %v", todoA.DueAt, due)
	}

	// Same user assigned in wsB.
	todoB, err := todos.Create(ctx, "u-owner-b", wsB.Workspace.ID, todoports.TodoInput{
		Title:      "Task in B",
		AssigneeID: strPtr("u-member"),
	}).Get()
	if err != nil {
		t.Fatalf("Create assigned todo in wsB: %v", err)
	}

	// Assigning to an outsider, unknown user, or member of only another workspace fails with KindInvalid (422).
	for _, badAssignee := range []string{"u-outsider", "u-unknown", "u-owner-b"} {
		_, err := todos.Create(ctx, "u-owner-a", wsA.Workspace.ID, todoports.TodoInput{
			Title:      "Invalid assignee",
			AssigneeID: strPtr(badAssignee),
		}).Get()
		requireKind(t, "create with non-member assignee "+badAssignee, err, apperrors.KindInvalid)

		_, err = todos.Update(ctx, "u-owner-a", wsA.Workspace.ID, todoA.ID, todoports.TodoInput{
			Title:      "Invalid update assignee",
			AssigneeID: strPtr(badAssignee),
		}).Get()
		requireKind(t, "update with non-member assignee "+badAssignee, err, apperrors.KindInvalid)
	}

	// Cross-workspace isolation: wsB cannot fetch or update wsA's todo.
	_, err = todos.GetByID(ctx, "u-owner-b", wsB.Workspace.ID, todoA.ID).Get()
	requireKind(t, "cross-workspace GetByID", err, apperrors.KindNotFound)
	_, err = todos.Update(ctx, "u-owner-b", wsB.Workspace.ID, todoA.ID, todoports.TodoInput{
		Title:      "Hijack",
		AssigneeID: strPtr("u-member"),
	}).Get()
	requireKind(t, "cross-workspace Update", err, apperrors.KindNotFound)

	// Member removal rule: removing u-member from wsA atomically unassigns their todos in wsA,
	// while leaving their todos in wsB intact.
	if _, err := workspaces.RemoveMember(ctx, "u-owner-a", wsA.Workspace.ID, "u-member").Get(); err != nil {
		t.Fatalf("RemoveMember u-member from wsA: %v", err)
	}

	gotA, err := todos.GetByID(ctx, "u-owner-a", wsA.Workspace.ID, todoA.ID).Get()
	if err != nil {
		t.Fatalf("GetByID todoA after removal: %v", err)
	}
	if gotA.AssigneeID != nil {
		t.Fatalf("todoA.AssigneeID after member removal = %v, want nil", *gotA.AssigneeID)
	}
	if gotA.DueAt == nil || !gotA.DueAt.Equal(due) {
		t.Fatalf("todoA.DueAt changed on member removal: %v", gotA.DueAt)
	}

	gotB, err := todos.GetByID(ctx, "u-owner-b", wsB.Workspace.ID, todoB.ID).Get()
	if err != nil {
		t.Fatalf("GetByID todoB after wsA removal: %v", err)
	}
	if gotB.AssigneeID == nil || *gotB.AssigneeID != "u-member" {
		t.Fatalf("todoB.AssigneeID = %v, want u-member preserved in wsB", gotB.AssigneeID)
	}

	// Assigning a todo in wsA to the removed (inactive) member fails with KindInvalid.
	_, err = todos.Update(ctx, "u-owner-a", wsA.Workspace.ID, todoA.ID, todoports.TodoInput{
		Title:      "Reassign inactive",
		AssigneeID: strPtr("u-member"),
	}).Get()
	requireKind(t, "assign removed member", err, apperrors.KindInvalid)

	// Re-adding u-member to wsA does not restore prior assignment, and explicit reassignment works.
	if _, err := workspaces.AddMember(ctx, "u-owner-a", wsA.Workspace.ID, tenantports.AddMemberInput{
		TargetUserID: "u-member", Role: "member",
	}).Get(); err != nil {
		t.Fatalf("re-add u-member to wsA: %v", err)
	}
	gotAAfterReadd, err := todos.GetByID(ctx, "u-owner-a", wsA.Workspace.ID, todoA.ID).Get()
	if err != nil || gotAAfterReadd.AssigneeID != nil {
		t.Fatalf("todoA after re-add = (%+v, %v), want still unassigned", gotAAfterReadd, err)
	}
	reassigned, err := todos.Update(ctx, "u-owner-a", wsA.Workspace.ID, todoA.ID, todoports.TodoInput{
		Title:      "Reassigned",
		AssigneeID: strPtr("u-member"),
	}).Get()
	if err != nil || reassigned.AssigneeID == nil || *reassigned.AssigneeID != "u-member" || reassigned.DueAt != nil {
		t.Fatalf("reassigned = (%+v, %v), want u-member and cleared due_at", reassigned, err)
	}
}

func TestTodoHTTPFilteringPaginationCountsAndIsolation(t *testing.T) {
	env := newIsolatedDB(t, true)
	seedGlobalUsers(t, env, "u-owner", "u-alice", "u-bob", "u-other")

	app, err := bootstrap.NewTenantAPI(t.Context(), newTenantConfig(env.RuntimeDSN), nil)
	if err != nil {
		t.Fatalf("NewTenantAPI: %v", err)
	}
	t.Cleanup(func() { _ = app.Shutdown() })

	tokOwner := issueTestToken(t, "u-owner", 15*time.Minute)
	tokOther := issueTestToken(t, "u-other", 15*time.Minute)

	doReq := func(method, path, token, body string, wantStatus int) []byte {
		t.Helper()
		var reader io.Reader
		if body != "" {
			reader = strings.NewReader(body)
		}
		req := httptest.NewRequest(method, path, reader)
		req.Header.Set("Authorization", "Bearer "+token)
		if body != "" {
			req.Header.Set("Content-Type", "application/json")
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

	// Create workspace A with u-owner, u-alice, u-bob; workspace B with u-other.
	var wsAEnv, wsBEnv struct {
		Data struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	_ = json.Unmarshal(doReq(http.MethodPost, "/workspaces", tokOwner, `{"name":"WS A"}`, http.StatusCreated), &wsAEnv)
	_ = json.Unmarshal(doReq(http.MethodPost, "/workspaces", tokOther, `{"name":"WS B"}`, http.StatusCreated), &wsBEnv)
	wsA := wsAEnv.Data.ID
	wsB := wsBEnv.Data.ID

	doReq(http.MethodPost, "/workspaces/"+wsA+"/members", tokOwner, `{"user_id":"u-alice","role":"member"}`, http.StatusCreated)
	doReq(http.MethodPost, "/workspaces/"+wsA+"/members", tokOwner, `{"user_id":"u-bob","role":"member"}`, http.StatusCreated)

	// Seed 5 todos in wsA and 1 in wsB.
	todoPayloads := []string{
		`{"title":"A1","assignee_id":"u-alice","completed":false,"due_at":"2026-12-10T10:00:00Z"}`,
		`{"title":"A2","assignee_id":"u-alice","completed":true,"due_at":"2026-12-15T10:00:00Z"}`,
		`{"title":"B1","assignee_id":"u-bob","completed":false,"due_at":"2026-12-20T10:00:00Z"}`,
		`{"title":"U1","completed":false}`,
		`{"title":"U2","completed":true,"due_at":"2026-12-25T10:00:00Z"}`,
	}
	for _, p := range todoPayloads {
		doReq(http.MethodPost, "/workspaces/"+wsA+"/todos", tokOwner, p, http.StatusCreated)
	}
	doReq(http.MethodPost, "/workspaces/"+wsB+"/todos", tokOther, `{"title":"OtherWS","assignee_id":"u-other","completed":false,"due_at":"2026-12-10T10:00:00Z"}`, http.StatusCreated)

	// Assigning wsB's owner in wsA via HTTP fails with 422.
	doReq(http.MethodPost, "/workspaces/"+wsA+"/todos", tokOwner, `{"title":"CrossWS","assignee_id":"u-other"}`, http.StatusUnprocessableEntity)

	type pageResp struct {
		Data []struct {
			ID         string     `json:"id"`
			Title      string     `json:"title"`
			Completed  bool       `json:"completed"`
			AssigneeID *string    `json:"assignee_id"`
			DueAt      *time.Time `json:"due_at"`
		} `json:"data"`
		Metadata struct {
			Pagination struct {
				Page     int `json:"page"`
				PageSize int `json:"page_size"`
				Count    int `json:"count"`
			} `json:"pagination"`
		} `json:"metadata"`
	}

	queryList := func(ws, token, q string) pageResp {
		t.Helper()
		raw := doReq(http.MethodGet, "/workspaces/"+ws+"/todos"+q, token, "", http.StatusOK)
		var out pageResp
		if err := json.Unmarshal(raw, &out); err != nil {
			t.Fatalf("unmarshal %s: %v", raw, err)
		}
		return out
	}

	// Unfiltered count = 5 in wsA, 1 in wsB.
	allA := queryList(wsA, tokOwner, "")
	if allA.Metadata.Pagination.Count != 5 || len(allA.Data) != 5 {
		t.Fatalf("unfiltered wsA = (len=%d, count=%d), want (5, 5)", len(allA.Data), allA.Metadata.Pagination.Count)
	}
	// Ascending ID order check.
	for i := 1; i < len(allA.Data); i++ {
		if allA.Data[i-1].ID >= allA.Data[i].ID {
			t.Fatalf("todos not in ascending ID order: %v >= %v", allA.Data[i-1].ID, allA.Data[i].ID)
		}
	}

	// Filter by assignee_id + pagination count.
	alicePage1 := queryList(wsA, tokOwner, "?assignee_id=u-alice&page=1&page_size=1")
	if alicePage1.Metadata.Pagination.Count != 2 || len(alicePage1.Data) != 1 {
		t.Fatalf("alice page 1 = (len=%d, count=%d), want (1, 2)", len(alicePage1.Data), alicePage1.Metadata.Pagination.Count)
	}
	aliceOpen := queryList(wsA, tokOwner, "?assignee_id=u-alice&completed=false")
	if aliceOpen.Metadata.Pagination.Count != 1 || len(aliceOpen.Data) != 1 || aliceOpen.Data[0].Title != "A1" {
		t.Fatalf("alice open = %+v, want A1", aliceOpen)
	}

	// Filter unassigned=true / unassigned=false.
	unassigned := queryList(wsA, tokOwner, "?unassigned=true")
	if unassigned.Metadata.Pagination.Count != 2 || len(unassigned.Data) != 2 {
		t.Fatalf("unassigned=true = (len=%d, count=%d), want (2, 2)", len(unassigned.Data), unassigned.Metadata.Pagination.Count)
	}
	assigned := queryList(wsA, tokOwner, "?unassigned=false")
	if assigned.Metadata.Pagination.Count != 3 || len(assigned.Data) != 3 {
		t.Fatalf("unassigned=false = (len=%d, count=%d), want (3, 3)", len(assigned.Data), assigned.Metadata.Pagination.Count)
	}

	// Filter by due date range and has_due_date.
	dueRange := queryList(wsA, tokOwner, "?due_after="+url.QueryEscape("2026-12-15T10:00:00Z")+"&due_before="+url.QueryEscape("2026-12-20T10:00:00Z"))
	if dueRange.Metadata.Pagination.Count != 2 || len(dueRange.Data) != 2 {
		t.Fatalf("due range [15..20] = (len=%d, count=%d), want (2, 2)", len(dueRange.Data), dueRange.Metadata.Pagination.Count)
	}
	noDue := queryList(wsA, tokOwner, "?has_due_date=false")
	if noDue.Metadata.Pagination.Count != 1 || len(noDue.Data) != 1 || noDue.Data[0].Title != "U1" {
		t.Fatalf("has_due_date=false = %+v, want U1", noDue)
	}
	hasDue := queryList(wsA, tokOwner, "?has_due_date=true")
	if hasDue.Metadata.Pagination.Count != 4 || len(hasDue.Data) != 4 {
		t.Fatalf("has_due_date=true = (len=%d, count=%d), want (4, 4)", len(hasDue.Data), hasDue.Metadata.Pagination.Count)
	}

	// Removing u-alice via HTTP atomically unassigns her todos in wsA.
	doReq(http.MethodDelete, "/workspaces/"+wsA+"/members/u-alice", tokOwner, "", http.StatusNoContent)
	aliceAfterRemoval := queryList(wsA, tokOwner, "?assignee_id=u-alice")
	if aliceAfterRemoval.Metadata.Pagination.Count != 0 || len(aliceAfterRemoval.Data) != 0 {
		t.Fatalf("u-alice todos after removal = %+v, want 0", aliceAfterRemoval)
	}
	unassignedAfterRemoval := queryList(wsA, tokOwner, "?unassigned=true")
	if unassignedAfterRemoval.Metadata.Pagination.Count != 4 || len(unassignedAfterRemoval.Data) != 4 {
		t.Fatalf("unassigned after u-alice removal = (len=%d, count=%d), want (4, 4)", len(unassignedAfterRemoval.Data), unassignedAfterRemoval.Metadata.Pagination.Count)
	}
}

func TestConcurrentTodoUpdatesAndMemberRemovalRace(t *testing.T) {
	env := newIsolatedDB(t, true)
	ctx := t.Context()
	seedGlobalUsers(t, env, "u-owner", "u-m1", "u-m2", "u-leaving")

	uow := store.NewUnitOfWork(env.RuntimeDB)
	todoRepo := todopg.NewTodoRepository(uow)
	workspaces := tenantservices.NewWorkspaceApplicationServiceWithCleanup(
		tenantpg.NewWorkspaceRepository(uow), uow, todoRepo,
	)
	todos := todoservices.NewTodoService(workspaces, uow, todoRepo)

	ws, err := workspaces.CreateWorkspace(ctx, "u-owner", "Concurrent WS").Get()
	if err != nil {
		t.Fatalf("create ws: %v", err)
	}
	for _, uid := range []string{"u-m1", "u-m2", "u-leaving"} {
		if _, err := workspaces.AddMember(ctx, "u-owner", ws.Workspace.ID, tenantports.AddMemberInput{
			TargetUserID: tenantports.UserID(uid), Role: "member",
		}).Get(); err != nil {
			t.Fatalf("add %s: %v", uid, err)
		}
	}

	// 1. Concurrent updates to assignee_id and due_at on one todo never produce torn fields.
	baseTodo, err := todos.Create(ctx, "u-owner", ws.Workspace.ID, todoports.TodoInput{Title: "start"}).Get()
	if err != nil {
		t.Fatal(err)
	}
	baseTime := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	const writers = 10
	var wg sync.WaitGroup
	errs := make(chan error, writers)
	for i := range writers {
		wg.Go(func() {
			assignee := "u-m1"
			if i%2 == 1 {
				assignee = "u-m2"
			}
			due := baseTime.Add(time.Duration(i) * time.Hour)
			_, err := todos.Update(ctx, "u-owner", ws.Workspace.ID, baseTodo.ID, todoports.TodoInput{
				Title:      fmt.Sprintf("item-%d", i),
				Completed:  i%2 == 0,
				AssigneeID: &assignee,
				DueAt:      &due,
			}).Get()
			errs <- err
		})
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatalf("concurrent todo update: %v", err)
		}
	}
	got, err := todos.GetByID(ctx, "u-owner", ws.Workspace.ID, baseTodo.ID).Get()
	if err != nil {
		t.Fatal(err)
	}
	var idx int
	if _, err := fmt.Sscanf(got.Title, "item-%d", &idx); err != nil {
		t.Fatalf("unexpected title %q", got.Title)
	}
	wantAssignee := "u-m1"
	if idx%2 == 1 {
		wantAssignee = "u-m2"
	}
	wantDue := baseTime.Add(time.Duration(idx) * time.Hour)
	if got.AssigneeID == nil || *got.AssigneeID != wantAssignee || got.DueAt == nil || !got.DueAt.Equal(wantDue) || got.Completed != (idx%2 == 0) {
		t.Fatalf("torn concurrent todo state: %+v (want assignee=%s due=%v completed=%t)", got, wantAssignee, wantDue, idx%2 == 0)
	}

	// 2. Concurrent todo creations assigning u-leaving racing with RemoveMember(u-leaving).
	// Every create either commits before removal (and is unassigned by removal) or fails with KindInvalid.
	var wg2 sync.WaitGroup
	raceErrs := make(chan error, writers)
	var removalErr error
	for i := range writers {
		wg2.Go(func() {
			_, err := todos.Create(ctx, "u-owner", ws.Workspace.ID, todoports.TodoInput{
				Title:      fmt.Sprintf("race-%d", i),
				AssigneeID: strPtr("u-leaving"),
			}).Get()
			raceErrs <- err
		})
	}
	wg2.Go(func() {
		_, err := workspaces.RemoveMember(ctx, "u-owner", ws.Workspace.ID, "u-leaving").Get()
		removalErr = err
	})
	wg2.Wait()
	close(raceErrs)
	if removalErr != nil {
		t.Fatalf("RemoveMember during assignment race: %v", removalErr)
	}
	for err := range raceErrs {
		if err == nil {
			continue
		}
		if kind, ok := errorKind(err); !ok || (kind != apperrors.KindInvalid && !errors.Is(err, apperrors.ErrRepositoryRetryTransaction)) {
			t.Fatalf("create vs remove-member race returned %v, want nil, KindInvalid, or retryable transaction failure", err)
		}
	}
	member, found, err := tenantpg.NewWorkspaceRepository(uow).GetMembership(ctx, ws.Workspace.ID, "u-leaving")
	if err != nil {
		t.Fatalf("GetMembership after removal race: %v", err)
	}
	if !found || member.Status != "inactive" {
		t.Fatalf("membership after removal race = (%+v, found=%t), want inactive", member, found)
	}

	remaining, err := todos.ListFiltered(ctx, "u-owner", ws.Workspace.ID, todoports.TodoFilter{
		AssigneeID: strPtr("u-leaving"),
	}, 1, 100).Get()
	if err != nil {
		t.Fatalf("ListFiltered u-leaving after race: %v", err)
	}
	if remaining.Count != 0 || len(remaining.Items) != 0 {
		t.Fatalf("found %d todos still assigned to removed member u-leaving after concurrent race", remaining.Count)
	}
}

func TestTodoAutoMigrateAddsColumnsCheckAndFilterIndexes(t *testing.T) {
	env := newIsolatedDB(t, false)
	ctx := t.Context()

	// Simulate an existing pre-feature todos table (with existing row) before AutoMigrate adds assignee_id and due_at.
	if err := env.MigratorDB.WithContext(ctx).Exec(`
		CREATE TABLE todos (
			id text PRIMARY KEY CONSTRAINT chk_todos_id CHECK (btrim(id) <> ''),
			tenant_id text,
			title text NOT NULL CONSTRAINT chk_todos_title CHECK (btrim(title) <> ''),
			description text NOT NULL DEFAULT '',
			completed boolean NOT NULL DEFAULT false,
			created_at timestamptz NOT NULL
		);
	`).Error; err != nil {
		t.Fatalf("create pre-feature todos table: %v", err)
	}

	if _, err := migrations.Run(ctx, env.MigratorDB); err != nil {
		t.Fatalf("migrations.Run: %v", err)
	}
	grantRuntimePermissions(t, env.MigratorDB, env.RuntimeDSN)

	// Seed a workspace and pre-existing row without assignee_id/due_at, then verify NULL preservation.
	if err := env.MigratorDB.WithContext(ctx).Exec(`
		INSERT INTO users (id, name, email, created_at) VALUES ('u-mig', 'Mig', 'mig@example.com', '2026-12-07T00:00:00Z');
		INSERT INTO tenants (id, name, status, created_at) VALUES ('ws-mig', 'Mig WS', 'active', '2026-12-07T00:00:00Z');
		INSERT INTO tenant_memberships (tenant_id, user_id, role, status, created_at) VALUES ('ws-mig', 'u-mig', 'owner', 'active', '2026-12-07T00:00:00Z');
		INSERT INTO todos (id, tenant_id, title, description, completed, created_at) VALUES ('td-pre', 'ws-mig', 'Legacy todo', '', false, '2026-12-07T00:00:00Z');
	`).Error; err != nil {
		t.Fatalf("seed migrated db: %v", err)
	}

	if err := database.VerifyTenantSchemaReady(ctx, env.RuntimeDB); err != nil {
		t.Fatalf("VerifyTenantSchemaReady: %v", err)
	}

	// Verify AutoMigrate created the three filter indexes and check constraint.
	var idxCount int64
	if err := env.MigratorDB.WithContext(ctx).Raw(`
		SELECT count(*)
		FROM pg_indexes
		WHERE schemaname = current_schema()
		  AND tablename = 'todos'
		  AND indexname IN ('idx_todos_tenant_assignee_id', 'idx_todos_tenant_completed_id', 'idx_todos_tenant_due_at_id')
	`).Scan(&idxCount).Error; err != nil {
		t.Fatalf("query todo indexes: %v", err)
	}
	if idxCount != 3 {
		t.Fatalf("todo filter index count = %d, want 3", idxCount)
	}

	if err := env.MigratorDB.WithContext(ctx).Exec(`
		INSERT INTO todos (id, tenant_id, title, description, completed, assignee_id, created_at)
		VALUES ('td-blank-assignee', 'ws-mig', 'Bad', '', false, '   ', '2026-12-07T00:00:00Z')
	`).Error; err == nil {
		t.Fatal("blank assignee_id insert succeeded, want chk_todos_assignee_id rejection")
	}

	uow := store.NewUnitOfWork(env.RuntimeDB)
	todoRepo := todopg.NewTodoRepository(uow)
	workspaces := tenantservices.NewWorkspaceApplicationServiceWithCleanup(
		tenantpg.NewWorkspaceRepository(uow), uow, todoRepo,
	)
	todos := todoservices.NewTodoService(workspaces, uow, todoRepo)
	got, err := todos.GetByID(ctx, "u-mig", "ws-mig", "td-pre").Get()
	if err != nil {
		t.Fatalf("GetByID pre-existing row: %v", err)
	}
	if got.AssigneeID != nil || got.DueAt != nil {
		t.Fatalf("pre-existing todo got assignee=%v due=%v, want both nil", got.AssigneeID, got.DueAt)
	}
}

func TestMemberRemovalRollsBackWhenTodoUnassignmentFails(t *testing.T) {
	env := newIsolatedDB(t, true)
	ctx := t.Context()
	seedGlobalUsers(t, env, "u-owner", "u-member")

	uow := store.NewUnitOfWork(env.RuntimeDB)
	todoRepo := todopg.NewTodoRepository(uow)
	workspaces := tenantservices.NewWorkspaceApplicationServiceWithCleanup(
		tenantpg.NewWorkspaceRepository(uow), uow, todoRepo,
	)
	todos := todoservices.NewTodoService(workspaces, uow, todoRepo)
	ws, err := workspaces.CreateWorkspace(ctx, "u-owner", "Rollback WS").Get()
	if err != nil {
		t.Fatalf("create workspace: %v", err)
	}
	if _, err := workspaces.AddMember(ctx, "u-owner", ws.Workspace.ID, tenantports.AddMemberInput{
		TargetUserID: "u-member", Role: "member",
	}).Get(); err != nil {
		t.Fatalf("add member: %v", err)
	}
	todo, err := todos.Create(ctx, "u-owner", ws.Workspace.ID, todoports.TodoInput{
		Title:      "Keep assignment",
		AssigneeID: strPtr("u-member"),
	}).Get()
	if err != nil {
		t.Fatalf("create assigned todo: %v", err)
	}

	// Simulate a storage failure during the cleanup UPDATE. Member deactivation
	// and unassignment must share one transaction, so neither change may commit.
	if err := env.MigratorDB.WithContext(ctx).Exec(`
		CREATE FUNCTION reject_todo_unassignment() RETURNS trigger AS $$
		BEGIN
			IF OLD.assignee_id IS NOT NULL AND NEW.assignee_id IS NULL THEN
				RAISE EXCEPTION 'injected todo unassignment failure';
			END IF;
			RETURN NEW;
		END;
		$$ LANGUAGE plpgsql;
		CREATE TRIGGER reject_todo_unassignment
		BEFORE UPDATE OF assignee_id ON todos
		FOR EACH ROW EXECUTE FUNCTION reject_todo_unassignment();
	`).Error; err != nil {
		t.Fatalf("install unassignment failure trigger: %v", err)
	}

	if _, err := workspaces.RemoveMember(ctx, "u-owner", ws.Workspace.ID, "u-member").Get(); err == nil {
		t.Fatal("RemoveMember succeeded, want injected unassignment failure")
	}

	membership, found, err := tenantpg.NewWorkspaceRepository(uow).GetMembership(ctx, ws.Workspace.ID, "u-member")
	if err != nil {
		t.Fatalf("read membership after failed removal: %v", err)
	}
	if !found || membership.Status != "active" {
		t.Fatalf("membership after failed removal = (%+v, found=%t), want active", membership, found)
	}
	got, err := todos.GetByID(ctx, "u-owner", ws.Workspace.ID, todo.ID).Get()
	if err != nil {
		t.Fatalf("read todo after failed removal: %v", err)
	}
	if got.AssigneeID == nil || *got.AssigneeID != "u-member" {
		t.Fatalf("assignee after failed removal = %v, want u-member", got.AssigneeID)
	}
}
