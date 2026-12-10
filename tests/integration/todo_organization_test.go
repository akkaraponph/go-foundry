//go:build integration

package integration_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"go-foundry/internal/adapters/bootstrap"
	coreports "go-foundry/internal/modules/core/ports"
	tenant "go-foundry/internal/modules/tenant/domain"
	tenantports "go-foundry/internal/modules/tenant/ports"
	"go-foundry/internal/modules/todo/adapters/handlers/dto"
	todopg "go-foundry/internal/modules/todo/adapters/repositories"
	todoports "go-foundry/internal/modules/todo/ports"
	"go-foundry/internal/platform/database"
	"go-foundry/internal/platform/database/migrations"
	"go-foundry/internal/platform/database/migrations/migrators"
	"go-foundry/internal/platform/database/store"
	"go-foundry/internal/platform/httpresponse"
	apperrors "go-foundry/internal/shared/errors"
	"go-foundry/internal/shared/helpers"

	"github.com/gofiber/fiber/v3"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/samber/mo"
	"gorm.io/gorm"
)

const (
	organizationOwner  = "u-org-owner"
	organizationMember = "u-org-member"
	organizationOther  = "u-org-other"
)

type organizationFixture struct {
	env testDBEnv
	app *bootstrap.App
	wsA coreports.TenantID
	wsB coreports.TenantID
}

func newOrganizationFixture(t *testing.T) organizationFixture {
	t.Helper()
	env := newIsolatedDB(t, true)
	seedGlobalUsers(t, env, organizationOwner, organizationMember, organizationOther)
	app, err := bootstrap.NewApp(t.Context(), newTenantConfig(env.RuntimeDSN), nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = app.Close() })
	a := mustOrganization(t, app.Workspaces.CreateWorkspace(t.Context(), organizationOwner, "Workspace A"))
	b := mustOrganization(t, app.Workspaces.CreateWorkspace(t.Context(), organizationOther, "Workspace B"))
	mustOrganization(t, app.Workspaces.AddMember(t.Context(), organizationOwner, a.Workspace.ID, tenantports.AddMemberInput{
		TargetUserID: organizationMember, Role: string(tenant.RoleMember),
	}))
	return organizationFixture{env: env, app: app, wsA: a.Workspace.ID, wsB: b.Workspace.ID}
}

func mustOrganization[T any](t *testing.T, result mo.Result[T]) T {
	t.Helper()
	value, err := result.Get()
	if err != nil {
		t.Fatal(err)
	}
	return value
}

func TestWorkspaceTodoLabelsConcurrentAndScoped(t *testing.T) {
	fx := newOrganizationFixture(t)
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	labels, todos := fx.app.Labels, fx.app.Todo
	const workers = 6

	start := make(chan struct{})
	created := make(chan error, workers)
	var group sync.WaitGroup
	for i := range workers {
		group.Go(func() {
			<-start
			name := "  Straße "
			if i%2 == 0 {
				name = "STRASSE"
			}
			_, err := labels.CreateLabel(ctx, organizationMember, fx.wsA, name).Get()
			created <- err
		})
	}
	close(start)
	group.Wait()
	close(created)
	success := 0
	for err := range created {
		if err == nil {
			success++
		} else {
			requireKind(t, "concurrent label create", err, apperrors.KindConflict)
		}
	}
	if success != 1 {
		t.Fatalf("successful creates = %d, want 1", success)
	}

	page := mustOrganization(t, labels.ListLabels(ctx, organizationMember, fx.wsA, 1, 1))
	if page.Count != 1 || len(page.Items) != 1 || page.Items[0].WorkspaceID != string(fx.wsA) || page.Items[0].CreatedAt.IsZero() {
		t.Fatalf("label page after concurrent creates = %+v", page)
	}
	label := page.Items[0]
	foreign := mustOrganization(t, labels.CreateLabel(ctx, organizationOther, fx.wsB, "Strasse"))
	second := mustOrganization(t, labels.CreateLabel(ctx, organizationMember, fx.wsA, "Later"))
	_, err := labels.RenameLabel(ctx, organizationMember, fx.wsA, second.ID, "strasse").Get()
	requireKind(t, "rename to duplicate", err, apperrors.KindConflict)
	renamed := mustOrganization(t, labels.RenameLabel(ctx, organizationMember, fx.wsA, label.ID, "  strasse \t"))
	if renamed.ID != label.ID || renamed.Name != "strasse" || !renamed.CreatedAt.Equal(label.CreatedAt) {
		t.Fatalf("renamed label = %+v", renamed)
	}
	if next := mustOrganization(t, labels.ListLabels(ctx, organizationMember, fx.wsA, 2, 1)); next.Count != 2 || len(next.Items) != 1 {
		t.Fatalf("second label page = %+v", next)
	}

	todo := mustOrganization(t, todos.Create(ctx, organizationMember, fx.wsA, todoports.TodoInput{Title: "todo"}))
	foreignTodo := mustOrganization(t, todos.Create(ctx, organizationOther, fx.wsB, todoports.TodoInput{Title: "foreign todo"}))
	mustOrganization(t, labels.RemoveTodoLabel(ctx, organizationMember, fx.wsA, todo.ID, label.ID))
	start = make(chan struct{})
	attached := make(chan error, workers)
	for range workers {
		group.Go(func() {
			<-start
			_, err := labels.AttachTodoLabel(ctx, organizationMember, fx.wsA, todo.ID, label.ID).Get()
			attached <- err
		})
	}
	close(start)
	group.Wait()
	close(attached)
	for err := range attached {
		if err != nil {
			t.Fatalf("duplicate attach = %v", err)
		}
	}
	var count int64
	if err := fx.env.MigratorDB.WithContext(ctx).Table("todo_labels").
		Where("tenant_id = ? AND todo_id = ? AND label_id = ?", fx.wsA, todo.ID, label.ID).Count(&count).Error; err != nil || count != 1 {
		t.Fatalf("stored associations = %d, %v", count, err)
	}

	for _, refs := range [][2]string{{foreignTodo.ID, label.ID}, {todo.ID, foreign.ID}, {todo.ID, "missing"}} {
		_, err := labels.AttachTodoLabel(ctx, organizationMember, fx.wsA, refs[0], refs[1]).Get()
		requireKind(t, "concealed attach", err, apperrors.KindNotFound)
		_, err = labels.RemoveTodoLabel(ctx, organizationMember, fx.wsA, refs[0], refs[1]).Get()
		requireKind(t, "concealed remove", err, apperrors.KindNotFound)
	}
	_, err = labels.DeleteLabel(ctx, organizationMember, fx.wsA, foreign.ID).Get()
	requireKind(t, "concealed foreign label delete", err, apperrors.KindNotFound)
	_, err = labels.ListLabels(ctx, organizationOther, fx.wsA, 1, 20).Get()
	if !errors.Is(err, tenant.ErrWorkspaceNotFound) {
		t.Fatalf("non-member list error = %v", err)
	}
	mustOrganization(t, labels.DeleteLabel(ctx, organizationMember, fx.wsA, label.ID))
	mustOrganization(t, todos.GetByID(ctx, organizationMember, fx.wsA, todo.ID))
	matches := mustOrganization(t, todos.ListFiltered(ctx, organizationMember, fx.wsA, todoports.TodoFilter{LabelID: &label.ID}, 1, 20))
	if matches.Count != 0 || len(matches.Items) != 0 {
		t.Fatalf("deleted label still attached: %+v", matches)
	}
	mustOrganization(t, labels.CreateLabel(ctx, organizationMember, fx.wsA, "strasse"))
}

func TestWorkspaceOrganizationHTTP(t *testing.T) {
	fx := newOrganizationFixture(t)
	api, err := bootstrap.NewTenantAPI(t.Context(), newTenantConfig(fx.env.RuntimeDSN), nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = api.Shutdown() })
	member := issueTestToken(t, organizationMember, time.Minute)
	ownerB := issueTestToken(t, organizationOther, time.Minute)
	ws := "/workspaces/" + string(fx.wsA)
	wsB := "/workspaces/" + string(fx.wsB)

	call := func(method, path, body string, want int) []byte {
		t.Helper()
		return organizationHTTP(t, api, member, method, path, body, want)
	}
	label := organizationData[dto.LabelResponse](t, call("POST", ws+"/labels", `{"name":"  Urgent "}`, 201))
	if label.Name != "Urgent" || label.WorkspaceID != string(fx.wsA) {
		t.Fatalf("label = %+v", label)
	}
	call("POST", ws+"/labels", `{"name":"uRGenT"}`, 409)
	call("POST", ws+"/labels", `{"name":" "}`, 422)
	call("POST", ws+"/labels", `{"name":13}`, 400)
	call("POST", ws+"/labels", `{"name":"OK","workspace_id":"forged"}`, 400)
	call("GET", ws+"/labels?page_size=101", "", 400)
	call("GET", ws+"/labels?unknown=yes", "", 400)
	call("PATCH", ws+"/labels/missing", `{"name":"Review"}`, 404)
	call("PATCH", ws+"/labels/"+label.ID, `{"name":"Review"}`, 200)
	labelPage := organizationPage[dto.LabelResponse](t, call("GET", ws+"/labels?page_size=1", "", 200))
	if labelPage.Metadata.Pagination.Count != 1 || len(labelPage.Data) != 1 || labelPage.Data[0].Name != "Review" {
		t.Fatalf("label page = %+v", labelPage)
	}
	organizationHTTP(t, api, "", "GET", ws+"/labels", "", 401)
	organizationHTTP(t, api, ownerB, "POST", ws+"/labels", `{"name":" "}`, 404)

	project := organizationData[dto.ProjectResponse](t, call("POST", ws+"/projects", `{"name":" Launch "}`, 201))
	if project.Name != "Launch" || project.Status != "active" || project.WorkspaceID != string(fx.wsA) || !project.CreatedAt.Equal(project.UpdatedAt) {
		t.Fatalf("project = %+v", project)
	}
	projectPath := ws + "/projects/" + project.ID
	otherProject := organizationData[dto.ProjectResponse](t, call("POST", ws+"/projects", `{"name":"Other"}`, 201))
	foreignProject := organizationData[dto.ProjectResponse](t, organizationHTTP(t, api, ownerB, "POST", wsB+"/projects", `{"name":"Foreign"}`, 201))
	call("POST", ws+"/projects", `{"name":"X","status":"unknown"}`, 422)
	call("GET", ws+"/projects/"+foreignProject.ID, "", 404)
	call("GET", ws+"/projects/%20", "", 400)
	organizationHTTP(t, api, ownerB, "GET", projectPath, "", 404)
	call("GET", projectPath, "", 200)
	archived := organizationData[dto.ProjectResponse](t, call("PUT", projectPath, `{"name":"Launch","status":"archived","description":" Team "}`, 200))
	if archived.Status != "archived" || archived.Description != "Team" || archived.UpdatedAt.Before(archived.CreatedAt) {
		t.Fatalf("updated project = %+v", archived)
	}
	preservedStatus := organizationData[dto.ProjectResponse](t, call("PUT", projectPath, `{"name":"Launch"}`, 200))
	if preservedStatus.Status != "archived" {
		t.Fatalf("omitted status changed: %+v", preservedStatus)
	}
	projectPage := organizationPage[dto.ProjectResponse](t, call("GET", ws+"/projects?page=2&page_size=1", "", 200))
	if projectPage.Metadata.Pagination.Count != 2 || len(projectPage.Data) != 1 {
		t.Fatalf("project page = %+v", projectPage)
	}

	milestonePath := projectPath + "/milestones"
	milestone := organizationData[dto.MilestoneResponse](t, call("POST", milestonePath, `{"title":"Beta","due_at":"2026-12-20T12:00:00+07:00"}`, 201))
	if milestone.ProjectID != project.ID || milestone.WorkspaceID != string(fx.wsA) || milestone.DueAt == nil || milestone.DueAt.Format(time.RFC3339) != "2026-12-20T05:00:00Z" {
		t.Fatalf("milestone = %+v", milestone)
	}
	otherMilestone := organizationData[dto.MilestoneResponse](t, call("POST", milestonePath, `{"title":"General availability"}`, 201))
	call("POST", milestonePath, `{"title":"Bad due date","due_at":"Tomorrow"}`, 422)
	call("POST", milestonePath, `{"title":"Bad completion","completed":null}`, 400)
	call("GET", milestonePath+"/"+milestone.ID, "", 200)
	call("GET", ws+"/projects/"+otherProject.ID+"/milestones/"+milestone.ID, "", 404)
	call("GET", ws+"/projects/"+foreignProject.ID+"/milestones", "", 404)
	paged := organizationPage[dto.MilestoneResponse](t, call("GET", milestonePath+"?page=3&page_size=1", "", 200))
	if paged.Metadata.Pagination.Count != 2 || len(paged.Data) != 0 || paged.Data == nil {
		t.Fatalf("milestone page past end = %+v", paged)
	}
	updated := organizationData[dto.MilestoneResponse](t, call("PUT", milestonePath+"/"+milestone.ID, `{"title":"Beta shipped","completed":true}`, 200))
	if updated.Title != "Beta shipped" || !updated.Completed || updated.DueAt != nil {
		t.Fatalf("updated milestone = %+v", updated)
	}

	todos := ws + "/todos"
	body := fmt.Sprintf(`{"title":"assigned","project_id":%q,"milestone_id":%q}`, project.ID, milestone.ID)
	first := organizationData[dto.TodoResponse](t, call("POST", todos, body, 201))
	second := organizationData[dto.TodoResponse](t, call("POST", todos, body, 201))
	completed := organizationData[dto.TodoResponse](t, call("POST", todos, strings.Replace(body, `"assigned"`, `"done","completed":true`, 1), 201))
	call("POST", todos, body, 201) // Same project and milestone, without a label.
	for _, id := range []string{first.ID, second.ID, completed.ID} {
		call("PUT", todos+"/"+id+"/labels/"+label.ID, "", 204)
	}
	call("PUT", todos+"/"+first.ID+"/labels/"+label.ID, "", 204)
	call("PUT", todos+"/"+first.ID+"/labels/%20", "", 400)
	call("DELETE", todos+"/"+first.ID+"/labels/missing", "", 404)
	call("POST", todos, fmt.Sprintf(`{"title":"wrong project","project_id":%q,"milestone_id":%q}`, otherProject.ID, milestone.ID), 404)
	call("POST", todos, fmt.Sprintf(`{"title":"foreign project","project_id":%q}`, foreignProject.ID), 404)
	call("POST", todos, fmt.Sprintf(`{"title":"no project","milestone_id":%q}`, milestone.ID), 422)
	call("POST", todos, `{"title":"numeric project","project_id":12}`, 400)
	for _, q := range []string{"label_id=", "project_id=%20", "milestone_id=%00", "project_id=x&project_id=y"} {
		call("GET", todos+"?"+q, "", 400)
	}
	filter := fmt.Sprintf("?label_id=%s&project_id=%s&milestone_id=%s&completed=false&page_size=1", label.ID, project.ID, milestone.ID)
	firstPage := organizationPage[dto.TodoResponse](t, call("GET", todos+filter, "", 200))
	secondPage := organizationPage[dto.TodoResponse](t, call("GET", todos+filter+"&page=2", "", 200))
	if firstPage.Metadata.Pagination.Count != 2 || secondPage.Metadata.Pagination.Count != 2 ||
		len(firstPage.Data) != 1 || len(secondPage.Data) != 1 || firstPage.Data[0].ID >= secondPage.Data[0].ID {
		t.Fatalf("filtered pages = %+v, %+v", firstPage, secondPage)
	}
	noMatch := organizationPage[dto.TodoResponse](t, call("GET", todos+"?project_id="+foreignProject.ID, "", 200))
	if noMatch.Metadata.Pagination.Count != 0 || len(noMatch.Data) != 0 {
		t.Fatalf("out-of-workspace filter = %+v", noMatch)
	}

	legacy := organizationData[dto.TodoResponse](t, call("PUT", todos+"/"+first.ID, `{"title":"Legacy client"}`, 200))
	if legacy.ProjectID == nil || *legacy.ProjectID != project.ID || legacy.MilestoneID == nil || *legacy.MilestoneID != milestone.ID {
		t.Fatalf("legacy update lost assignment: %+v", legacy)
	}
	moved := organizationData[dto.TodoResponse](t, call("PUT", todos+"/"+first.ID, fmt.Sprintf(`{"title":"Moved","project_id":%q}`, otherProject.ID), 200))
	if moved.ProjectID == nil || *moved.ProjectID != otherProject.ID || moved.MilestoneID != nil {
		t.Fatalf("project move = %+v", moved)
	}
	cleared := organizationData[dto.TodoResponse](t, call("PUT", todos+"/"+first.ID, `{"title":"Cleared","project_id":null}`, 200))
	if cleared.ProjectID != nil || cleared.MilestoneID != nil {
		t.Fatalf("cleared project = %+v", cleared)
	}
	movedMilestone := organizationData[dto.TodoResponse](t, call("PUT", todos+"/"+second.ID, fmt.Sprintf(`{"title":"Next milestone","milestone_id":%q}`, otherMilestone.ID), 200))
	if movedMilestone.ProjectID == nil || movedMilestone.MilestoneID == nil || *movedMilestone.MilestoneID != otherMilestone.ID {
		t.Fatalf("milestone-only update = %+v", movedMilestone)
	}

	call("DELETE", milestonePath+"/"+milestone.ID, "", 204)
	afterMilestoneDelete := organizationData[dto.TodoResponse](t, call("GET", todos+"/"+completed.ID, "", 200))
	if afterMilestoneDelete.ProjectID == nil || *afterMilestoneDelete.ProjectID != project.ID || afterMilestoneDelete.MilestoneID != nil {
		t.Fatalf("todo after milestone delete = %+v", afterMilestoneDelete)
	}
	call("DELETE", projectPath, "", 204)
	call("GET", milestonePath+"/"+otherMilestone.ID, "", 404)
	afterProjectDelete := organizationData[dto.TodoResponse](t, call("GET", todos+"/"+second.ID, "", 200))
	if afterProjectDelete.ProjectID != nil || afterProjectDelete.MilestoneID != nil {
		t.Fatalf("todo after project delete = %+v", afterProjectDelete)
	}
	call("DELETE", todos+"/"+first.ID+"/labels/"+label.ID, "", 204)
	call("DELETE", todos+"/"+first.ID+"/labels/"+label.ID, "", 204)
	call("DELETE", ws+"/labels/"+label.ID, "", 204)
	call("GET", todos+"/"+second.ID, "", 200)
}

func organizationHTTP(t *testing.T, api *fiber.App, token, method, path, body string, want int) []byte {
	t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	res, err := api.Test(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	data, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatal(err)
	}
	if res.StatusCode != want || (want == http.StatusNoContent && len(data) != 0) {
		t.Fatalf("%s %s = %d %s; want %d", method, path, res.StatusCode, data, want)
	}
	if want != http.StatusNoContent {
		var envelope httpresponse.Envelope[json.RawMessage, json.RawMessage]
		if err := json.Unmarshal(data, &envelope); err != nil || envelope.StatusCode != want || envelope.Message == "" || envelope.Data == nil || envelope.Metadata == nil {
			t.Fatalf("invalid envelope for %s %s: %s (%v)", method, path, data, err)
		}
	}
	return data
}

func organizationData[T any](t *testing.T, data []byte) T {
	t.Helper()
	var envelope httpresponse.Envelope[T, any]
	if err := json.Unmarshal(data, &envelope); err != nil {
		t.Fatal(err)
	}
	return envelope.Data
}

func organizationPage[T any](t *testing.T, data []byte) httpresponse.Envelope[[]T, httpresponse.PageMetadata] {
	t.Helper()
	var envelope httpresponse.Envelope[[]T, httpresponse.PageMetadata]
	if err := json.Unmarshal(data, &envelope); err != nil {
		t.Fatal(err)
	}
	return envelope
}

func TestWorkspaceOrganizationDatabaseConstraintsAndRLS(t *testing.T) {
	fx := newOrganizationFixture(t)
	ctx := t.Context()
	projects, labels, todos := fx.app.Projects, fx.app.Labels, fx.app.Todo
	projectA := mustOrganization(t, projects.CreateProject(ctx, organizationMember, fx.wsA, todoports.ProjectInput{Name: "A"}))
	projectB := mustOrganization(t, projects.CreateProject(ctx, organizationOther, fx.wsB, todoports.ProjectInput{Name: "B"}))
	milestoneA := mustOrganization(t, projects.CreateMilestone(ctx, organizationMember, fx.wsA, projectA.ID, todoports.MilestoneInput{Title: "A milestone"}))
	milestoneB := mustOrganization(t, projects.CreateMilestone(ctx, organizationOther, fx.wsB, projectB.ID, todoports.MilestoneInput{Title: "B milestone"}))
	labelA := mustOrganization(t, labels.CreateLabel(ctx, organizationMember, fx.wsA, "Label A"))
	labelB := mustOrganization(t, labels.CreateLabel(ctx, organizationOther, fx.wsB, "Label B"))
	todoA := mustOrganization(t, todos.Create(ctx, organizationMember, fx.wsA, todoports.TodoInput{Title: "A"}))
	todoB := mustOrganization(t, todos.Create(ctx, organizationOther, fx.wsB, todoports.TodoInput{Title: "B"}))
	mustOrganization(t, labels.AttachTodoLabel(ctx, organizationMember, fx.wsA, todoA.ID, labelA.ID))
	mustOrganization(t, labels.AttachTodoLabel(ctx, organizationOther, fx.wsB, todoB.ID, labelB.ID))

	runtime := fx.env.RuntimeDB.WithContext(ctx)
	scoped := func(tenantID coreports.TenantID, fn func(*gorm.DB) error) error {
		return runtime.Transaction(func(tx *gorm.DB) error {
			if err := tx.Exec("SELECT set_config('app.tenant_id', ?, true)", string(tenantID)).Error; err != nil {
				return err
			}
			return fn(tx)
		})
	}
	checkCounts := func(tx *gorm.DB, want int64) error {
		for _, table := range []string{"labels", "todo_labels", "projects", "milestones"} {
			var count int64
			if err := tx.Table(table).Count(&count).Error; err != nil {
				return err
			}
			if count != want {
				return fmt.Errorf("%s visible count = %d; want %d", table, count, want)
			}
		}
		return nil
	}
	if err := checkCounts(runtime, 0); err != nil {
		t.Fatal(err)
	}
	if err := scoped(fx.wsA, func(tx *gorm.DB) error {
		if err := checkCounts(tx, 1); err != nil {
			return err
		}
		var foreignCount int64
		if err := tx.Table("projects").Where("id = ?", projectB.ID).Count(&foreignCount).Error; err != nil {
			return err
		}
		if foreignCount != 0 {
			return fmt.Errorf("foreign project visible under RLS for %s", fx.wsA)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if err := checkCounts(runtime, 0); err != nil {
		t.Fatalf("tenant scope leaked from transaction: %v", err)
	}

	uow := store.NewUnitOfWork(fx.env.RuntimeDB)
	repo := todopg.NewTodoRepository(uow)
	if _, err := repo.CountLabels(ctx, fx.wsA); !errors.Is(err, helpers.ErrMissingTenantScope) {
		t.Fatalf("unbound label repository = %v", err)
	}
	err := uow.UnitOfWork(ctx, func(txCtx context.Context) error {
		bound, err := helpers.BindTenant(txCtx, uow, coreports.Access{TenantID: fx.wsA, ActorID: organizationMember})
		if err != nil {
			return err
		}
		_, err = repo.GetProject(bound, fx.wsB, projectB.ID)
		return err
	})
	if !errors.Is(err, helpers.ErrMismatchedTenantScope) {
		t.Fatalf("mismatched project repository = %v", err)
	}

	association := "INSERT INTO todo_labels (tenant_id, todo_id, label_id) VALUES (?, ?, ?)"
	insertLabel := "INSERT INTO labels (id, tenant_id, name, created_at) VALUES (?, ?, ?, now())"
	insertMilestone := "INSERT INTO milestones (id, tenant_id, project_id, title) VALUES (?, ?, ?, 'Raw milestone')"
	assign := "UPDATE todos SET project_id = ?, milestone_id = ? WHERE tenant_id = ? AND id = ?"
	for _, tt := range []struct {
		name, state, query string
		args               []any
	}{
		{"cross-tenant label write", "42501", insertLabel, []any{"raw", fx.wsB, "New"}},
		{"cross-tenant association write", "42501", association, []any{fx.wsB, todoB.ID, labelB.ID}},
		{"cross-tenant project write", "42501", "INSERT INTO projects (id, tenant_id, name, created_at, updated_at) VALUES ('raw', ?, 'Raw', now(), now())", []any{fx.wsB}},
		{"cross-tenant milestone write", "42501", insertMilestone, []any{"raw", fx.wsB, projectB.ID}},
		{"cross-tenant association label", "23503", association, []any{fx.wsA, todoA.ID, labelB.ID}},
		{"cross-tenant association todo", "23503", association, []any{fx.wsA, todoB.ID, labelA.ID}},
		{"duplicate association", "23505", association, []any{fx.wsA, todoA.ID, labelA.ID}},
		{"duplicate case-insensitive label", "23505", insertLabel, []any{"raw", fx.wsA, "LABEL A"}},
		{"untrimmed label", "23514", insertLabel, []any{"raw", fx.wsA, "\u2003Label C"}},
		{"cross-tenant milestone project", "23503", insertMilestone, []any{"raw", fx.wsA, projectB.ID}},
		{"cross-tenant todo project", "23503", assign, []any{projectB.ID, nil, fx.wsA, todoA.ID}},
		{"cross-tenant todo milestone", "23503", assign, []any{projectA.ID, milestoneB.ID, fx.wsA, todoA.ID}},
		{"milestone needs project", "23514", assign, []any{nil, milestoneA.ID, fx.wsA, todoA.ID}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			err := scoped(fx.wsA, func(tx *gorm.DB) error {
				return tx.Exec(tt.query, tt.args...).Error
			})
			pgErr, ok := errors.AsType[*pgconn.PgError](err)
			if !ok || pgErr.Code != tt.state {
				t.Fatalf("got %v; want SQLSTATE %s", err, tt.state)
			}
		})
	}

	otherProject := mustOrganization(t, projects.CreateProject(ctx, organizationMember, fx.wsA, todoports.ProjectInput{Name: "Other A"}))
	err = scoped(fx.wsA, func(tx *gorm.DB) error {
		return tx.Exec(assign, otherProject.ID, milestoneA.ID, fx.wsA, todoA.ID).Error
	})
	if pgErr, ok := errors.AsType[*pgconn.PgError](err); !ok || pgErr.Code != "23503" {
		t.Fatalf("milestone from another project = %v; want foreign key violation", err)
	}

	// Delete through SQL to exercise the database's full cleanup behavior.
	if err := scoped(fx.wsA, func(tx *gorm.DB) error {
		if err := tx.Exec(assign, projectA.ID, milestoneA.ID, fx.wsA, todoA.ID).Error; err != nil {
			return err
		}
		return tx.Exec("DELETE FROM projects WHERE tenant_id = ? AND id = ?", fx.wsA, projectA.ID).Error
	}); err != nil {
		t.Fatal(err)
	}
	persisted := mustOrganization(t, todos.GetByID(ctx, organizationMember, fx.wsA, todoA.ID))
	if persisted.ProjectID != nil || persisted.MilestoneID != nil {
		t.Fatalf("project deletion left a todo association: %+v", persisted)
	}
	_, err = projects.GetMilestone(ctx, organizationMember, fx.wsA, projectA.ID, milestoneA.ID).Get()
	requireKind(t, "cascaded milestone", err, apperrors.KindNotFound)
	mustOrganization(t, projects.GetMilestone(ctx, organizationOther, fx.wsB, projectB.ID, milestoneB.ID))

	// Startup must fail after either organization migration is rolled back,
	// even though AutoMigrate's tables remain.
	if _, err := migrators.DownTo(ctx, fx.env.MigratorDB, 4); err != nil {
		t.Fatal(err)
	}
	if err := database.VerifyTenantSchemaReady(ctx, fx.env.RuntimeDB); err == nil {
		t.Fatal("readiness accepted organization tables without RLS policies")
	}
	if _, err := migrations.Run(ctx, fx.env.MigratorDB); err != nil {
		t.Fatal(err)
	}
	if err := database.VerifyTenantSchemaReady(ctx, fx.env.RuntimeDB); err != nil {
		t.Fatalf("readiness after restoring migrations: %v", err)
	}
}
