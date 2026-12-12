//go:build integration

package integration_test

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"go-foundry/internal/adapters/bootstrap"
	"go-foundry/internal/modules/core/domain"
	core "go-foundry/internal/modules/core/ports"
	tenantpg "go-foundry/internal/modules/tenant/adapters/repository"
	tenant "go-foundry/internal/modules/tenant/domain"
	tenantports "go-foundry/internal/modules/tenant/ports"
	"go-foundry/internal/modules/tenant/services"
	"go-foundry/internal/modules/todo/ports"
	"go-foundry/internal/platform/database"
	"go-foundry/internal/platform/database/inbox"
	"go-foundry/internal/platform/database/models"
	"go-foundry/internal/platform/database/store"
	apperrors "go-foundry/internal/shared/errors"
)

func checkCollab(t *testing.T, e error) {
	t.Helper()
	if e != nil {
		t.Fatal(e)
	}
}

func concurrentSuccess(t *testing.T, fn func() error) {
	t.Helper()
	var wg sync.WaitGroup
	start := make(chan struct{})
	for range 5 {
		wg.Go(func() {
			<-start
			if e := fn(); e != nil {
				t.Error(e)
			}
		})
	}
	close(start)
	wg.Wait()
}

func TestCollaborationInvitations(t *testing.T) {
	fx := newOrganizationFixture(t)
	ctx := t.Context()
	w := fx.wsA
	seedGlobalUsers(t, fx.env, "guest", "admin")
	mustOrganization(t, fx.app.Workspaces.AddMember(ctx, organizationOwner, w, tenantports.AddMemberInput{TargetUserID: "admin", Role: "admin"}))
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	uow := store.NewUnitOfWork(fx.env.RuntimeDB)
	s := services.NewInbox(tenantpg.NewWorkspaceRepository(uow), uow, func() time.Time { return now }, nil)
	for _, email := range []string{"guest@example.com", "unknown@example.com"} {
		if _, e := s.Invite(ctx, organizationMember, w, email, "member"); !apperrors.Is(e, tenant.ErrPermissionDenied) {
			t.Fatal(e)
		}
		if _, e := s.Invite(ctx, "admin", w, email, "admin"); !apperrors.Is(e, tenant.ErrPermissionDenied) {
			t.Fatal(e)
		}
	}
	if _, e := s.Invite(ctx, organizationOwner, w, "guest@example.com", "owner"); !apperrors.Is(e, tenant.ErrInvalidRole) {
		t.Fatal(e)
	}
	i, e := s.Invite(ctx, "admin", w, "GUEST@example.com", "member")
	checkCollab(t, e)
	if _, e = s.Invite(ctx, organizationOwner, w, "guest@example.com", "admin"); !apperrors.Is(e, tenant.ErrPending) {
		t.Fatal(e)
	}
	if _, e = s.ResolveInvitation(ctx, organizationMember, w, i.ID, "accepted"); !apperrors.Is(e, tenant.ErrInvitationMissing) {
		t.Fatal(e)
	}
	if _, e = s.ResolveInvitation(ctx, "guest", fx.wsB, i.ID, "accepted"); !apperrors.Is(e, tenant.ErrInvitationMissing) {
		t.Fatal(e)
	}
	now = now.Add(168 * time.Hour)
	if _, e = s.ResolveInvitation(ctx, "guest", w, i.ID, "accepted"); !apperrors.Is(e, tenant.ErrInvitationClosed) {
		t.Fatal(e)
	}
	page, e := s.ListInvitations(ctx, "guest", "", 1, 20)
	checkCollab(t, e)
	if page.Count != 0 {
		t.Fatal(page)
	}
	for _, status := range []string{"revoked", "declined", "accepted"} {
		i, e = s.Invite(ctx, organizationOwner, w, "guest@example.com", "admin")
		checkCollab(t, e)
		actor := core.UserID("guest")
		if status == "revoked" {
			actor = organizationOwner
		}
		if status == "accepted" {
			checkCollab(t, fx.env.MigratorDB.Exec("ALTER TABLE notifications ADD CONSTRAINT reject_accept CHECK (type <> 'invitation.accepted')").Error)
			if _, e = s.ResolveInvitation(ctx, actor, w, i.ID, status); e == nil {
				t.Fatal("notification failure committed")
			}
			if _, found, e := tenantpg.NewWorkspaceRepository(uow).GetMembership(ctx, w, actor); e != nil || found {
				t.Fatal("membership leaked", e)
			}
			checkCollab(t, fx.env.MigratorDB.Exec("ALTER TABLE notifications DROP CONSTRAINT reject_accept").Error)
		}
		concurrentSuccess(t, func() error { _, e := s.ResolveInvitation(ctx, actor, w, i.ID, status); return e })
		if status != "accepted" {
			if _, e = s.ResolveInvitation(ctx, "guest", w, i.ID, "accepted"); !apperrors.Is(e, tenant.ErrInvitationClosed) {
				t.Fatal(e)
			}
		}
	}
	m, found, e := tenantpg.NewWorkspaceRepository(uow).GetMembership(ctx, w, "guest")
	if e != nil || !found || m.Role != tenant.RoleAdmin {
		t.Fatal(m, e)
	}
	notifications, e := s.ListNotifications(ctx, organizationOwner, nil, 1, 20)
	checkCollab(t, e)
	if notifications.Count != 2 {
		t.Fatal(notifications)
	}
	all, e := s.ListInvitations(ctx, "admin", w, 1, 2)
	checkCollab(t, e)
	if all.Count != 4 || len(all.Items) != 2 {
		t.Fatal(all)
	}
}

func TestCollaborationNotificationsHTTP(t *testing.T) {
	fx := newOrganizationFixture(t)
	api, e := bootstrap.NewTenantAPI(t.Context(), newTenantConfig(fx.env.RuntimeDSN), nil)
	checkCollab(t, e)
	t.Cleanup(func() { _ = api.Shutdown() })
	owner := issueTestToken(t, organizationOwner, time.Hour)
	member := issueTestToken(t, organizationMember, time.Hour)
	other := issueTestToken(t, organizationOther, time.Hour)
	base := "/workspaces/" + string(fx.wsA)
	call := func(token, method, path, body string, status int) []byte {
		t.Helper()
		return organizationHTTP(t, api, token, method, path, body, status)
	}
	call("", "GET", "/notifications", "", 401)
	inv := organizationData[map[string]any](t, call(owner, "POST", base+"/invitations", `{"email":"u-org-other@example.com","role":"member"}`, 201))
	call(other, "GET", "/invitations", "", 200)
	call(other, "POST", base+"/invitations/"+inv["id"].(string)+"/decline", "", 200)
	todo := organizationData[map[string]any](t, call(owner, "POST", base+"/todos", `{"title":"Task","assignee_id":"u-org-member"}`, 201))
	path := base + "/todos/" + todo["id"].(string)
	for _, actor := range []string{owner, member} {
		call(actor, "POST", path+"/comments", `{"body":"confidential comment"}`, 201)
	}
	call(member, "GET", path+"/activity", "", 200)
	data := call(member, "GET", "/notifications?read=false&page_size=1", "", 200)
	if strings.Contains(string(data), "confidential") || !strings.Contains(string(data), `"count":2`) {
		t.Fatal(string(data))
	}
	one := organizationData[[]map[string]any](t, data)
	if len(one) != 1 || one[0]["type"] != "todo.commented" {
		t.Fatal(one)
	}
	read := "/notifications/" + one[0]["id"].(string) + "/read"
	call(owner, "PATCH", read, "", 404)
	for range 2 {
		call(member, "PATCH", read, "", 204)
	}
	if len(organizationData[[]any](t, call(member, "GET", "/notifications?read=true", "", 200))) != 1 {
		t.Fatal("read count")
	}
	call(member, "POST", "/notifications/read-all", "", 204)
	if len(organizationData[[]any](t, call(member, "GET", "/notifications?read=false", "", 200))) != 0 {
		t.Fatal("unread count")
	}
	call(owner, "DELETE", base+"/members/"+organizationMember, "", 204)
	call(member, "GET", path+"/activity", "", 404)
	call(member, "GET", "/notifications", "", 200)
	call(owner, "GET", "/notifications?read=1", "", 400)
	uow := store.NewUnitOfWork(fx.env.RuntimeDB)
	checkCollab(t, uow.UnitOfWork(t.Context(), func(ctx context.Context) error {
		for range 2 {
			if err := inbox.InsertNotification(ctx, uow, models.Notification{TenantID: string(fx.wsA), RecipientID: organizationMember, Type: "todo.assigned", ResourceID: "example", EventID: "same", CreatedAt: time.Now()}); err != nil {
				return err
			}
		}
		return nil
	}))
	if len(organizationData[[]any](t, call(member, "GET", "/notifications?read=false", "", 200))) != 1 {
		t.Fatal("duplicate event")
	}
}

func TestCollaborationRecurrence(t *testing.T) {
	fx := newOrganizationFixture(t)
	ctx := t.Context()
	app := fx.app
	w := fx.wsA
	const a = organizationOwner
	project := mustOrganization(t, app.Projects.CreateProject(ctx, a, w, ports.ProjectInput{Name: "Release"}))
	milestone := mustOrganization(t, app.Projects.CreateMilestone(ctx, a, w, project.ID, ports.MilestoneInput{Title: "Test"}))
	label := mustOrganization(t, app.Labels.CreateLabel(ctx, a, w, "Ops"))
	due := time.Date(2024, 1, 31, 8, 0, 0, 0, time.UTC)
	member := organizationMember
	input := ports.TodoInput{Title: "Review", Description: "Details", AssigneeID: &member, ProjectID: &project.ID, MilestoneID: &milestone.ID, DueAt: &due, Recurrence: &domain.Recurrence{Frequency: "monthly", Interval: 1}}
	parent := mustOrganization(t, app.Todo.Create(ctx, a, w, input))
	mustOrganization(t, app.Labels.AttachTodoLabel(ctx, a, w, parent.ID, label.ID))
	input.Completed = true
	input.ProjectID = nil
	input.MilestoneID = nil
	input.Recurrence = nil
	checkCollab(t, fx.env.MigratorDB.Exec("ALTER TABLE todo_activities ADD CONSTRAINT no_child CHECK(next_id IS NULL)").Error)
	if _, e := app.Todo.Update(ctx, a, w, parent.ID, input).Get(); e == nil {
		t.Fatal("expected rollback")
	}
	if mustOrganization(t, app.Todo.GetByID(ctx, a, w, parent.ID)).Completed || mustOrganization(t, app.Todo.List(ctx, a, w, 1, 20)).Count != 1 {
		t.Fatal("partial completion")
	}
	notifications, e := app.Inbox.ListNotifications(ctx, organizationMember, nil, 1, 20)
	checkCollab(t, e)
	if notifications.Count != 1 {
		t.Fatal("orphan notification")
	}
	checkCollab(t, fx.env.MigratorDB.Exec("ALTER TABLE todo_activities DROP CONSTRAINT no_child").Error)
	concurrentSuccess(t, func() error { _, e := app.Todo.Update(ctx, a, w, parent.ID, input).Get(); return e })
	activity, e := app.Activity.ListActivity(ctx, a, w, parent.ID, 1, 20)
	checkCollab(t, e)
	if activity.Count != 2 || activity.Items[0].NextID == nil {
		t.Fatal(activity)
	}
	for _, completed := range []bool{false, true, true} {
		input.Completed = completed
		mustOrganization(t, app.Todo.Update(ctx, a, w, parent.ID, input))
	}
	page := mustOrganization(t, app.Todo.ListFiltered(ctx, a, w, ports.TodoFilter{LabelID: &label.ID, ProjectID: &project.ID, MilestoneID: &milestone.ID, AssigneeID: &member, Sort: "-due_at"}, 1, 10))
	if page.Count != 2 || len(page.Items) != 2 {
		t.Fatal(page)
	}
	next := page.Items[0]
	if next.ID != *activity.Items[0].NextID || next.Completed || next.Recurrence == nil || next.DueAt.Format(time.DateOnly) != "2024-02-29" || next.Description != input.Description {
		t.Fatal(next)
	}
	notifications, e = app.Inbox.ListNotifications(ctx, organizationMember, nil, 1, 20)
	checkCollab(t, e)
	if notifications.Count != 2 {
		t.Fatal(notifications)
	}
	if mustOrganization(t, app.Todo.List(ctx, organizationOther, fx.wsB, 1, 20)).Count != 0 {
		t.Fatal("tenant leak")
	}
	mustOrganization(t, app.Todo.Delete(ctx, a, w, next.ID))
	for _, completed := range []bool{false, true} {
		input.Completed = completed
		mustOrganization(t, app.Todo.Update(ctx, a, w, parent.ID, input))
	}
	if mustOrganization(t, app.Todo.List(ctx, a, w, 1, 20)).Count != 1 {
		t.Fatal("regenerated after delete")
	}
}

func TestCollaborationViews(t *testing.T) {
	fx := newOrganizationFixture(t)
	ctx := t.Context()
	app := fx.app
	w := fx.wsA
	const a = organizationOwner
	seedGlobalUsers(t, fx.env, "viewer", "admin")
	for id, role := range map[core.UserID]string{"viewer": "member", "admin": "admin"} {
		mustOrganization(t, app.Workspaces.AddMember(ctx, a, w, tenantports.AddMemberInput{TargetUserID: id, Role: role}))
	}
	label := mustOrganization(t, app.Labels.CreateLabel(ctx, a, w, "Ops"))
	other := mustOrganization(t, app.Labels.CreateLabel(ctx, a, w, "Extra"))
	due := time.Now().UTC()
	for j, title := range []string{"Alpha %_", "Beta", "Gamma"} {
		in := ports.TodoInput{Title: title}
		if j == 1 {
			in.Description = "ALPHA %_"
			in.DueAt = &due
		}
		todo := mustOrganization(t, app.Todo.Create(ctx, a, w, in))
		for _, l := range []string{label.ID, other.ID} {
			mustOrganization(t, app.Labels.AttachTodoLabel(ctx, a, w, todo.ID, l))
		}
	}
	in := ports.View{Name: "My view", Filters: ports.TodoFilter{Search: "alpha %_", Sort: "-due_at", LabelID: &label.ID}}
	v, e := app.Views.SaveView(ctx, organizationMember, w, "", in)
	checkCollab(t, e)
	for _, actor := range []core.UserID{a, "viewer", "admin"} {
		if _, e = app.Views.GetView(ctx, actor, w, v.ID); !apperrors.Is(e, ports.ErrViewMissing) {
			t.Fatal(e)
		}
		if e = app.Views.DeleteView(ctx, actor, w, v.ID); !apperrors.Is(e, ports.ErrViewMissing) {
			t.Fatal(e)
		}
	}
	in.Shared = true
	_, e = app.Views.SaveView(ctx, organizationMember, w, v.ID, in)
	checkCollab(t, e)
	if _, e = app.Views.SaveView(ctx, "viewer", w, v.ID, in); !apperrors.Is(e, ports.ErrViewDenied) {
		t.Fatal(e)
	}
	if e = app.Views.DeleteView(ctx, "viewer", w, v.ID); !apperrors.Is(e, ports.ErrViewDenied) {
		t.Fatal(e)
	}
	_, e = app.Views.SaveView(ctx, "admin", w, v.ID, in)
	checkCollab(t, e)
	if _, e = app.Views.ExecuteView(ctx, organizationOther, fx.wsB, v.ID, 1, 10); !apperrors.Is(e, ports.ErrViewMissing) {
		t.Fatal(e)
	}
	for j, title := range []string{"Beta", "Alpha %_"} {
		page, e := app.Views.ExecuteView(ctx, "viewer", w, v.ID, j+1, 1)
		checkCollab(t, e)
		if page.Count != 2 || len(page.Items) != 1 || page.Items[0].Title != title {
			t.Fatal(page)
		}
	}
	direct := mustOrganization(t, app.Todo.ListFiltered(ctx, a, w, ports.TodoFilter{Sort: "title", Search: "%_"}, 1, 5))
	if direct.Count != 2 || direct.Items[0].Title != "Alpha %_" {
		t.Fatal(direct)
	}
	mustOrganization(t, app.Workspaces.RemoveMember(ctx, a, w, "viewer"))
	if _, e = app.Views.ExecuteView(ctx, "viewer", w, v.ID, 1, 10); e == nil {
		t.Fatal("revoked access")
	}
	mustOrganization(t, app.Labels.DeleteLabel(ctx, a, w, label.ID))
	if _, e = app.Views.ExecuteView(ctx, a, w, v.ID, 1, 10); !apperrors.Is(e, ports.ErrStaleView) {
		t.Fatal(e)
	}
	checkCollab(t, app.Views.DeleteView(ctx, a, w, v.ID))
}

func TestCollaborationTodoHTTP(t *testing.T) {
	fx := newOrganizationFixture(t)
	api, e := bootstrap.NewTenantAPI(t.Context(), newTenantConfig(fx.env.RuntimeDSN), nil)
	checkCollab(t, e)
	t.Cleanup(func() { _ = api.Shutdown() })
	owner := issueTestToken(t, organizationOwner, time.Hour)
	call := func(method, path, body string, status int) []byte {
		t.Helper()
		return organizationHTTP(t, api, owner, method, "/workspaces/"+string(fx.wsA)+path, body, status)
	}
	call("POST", "/todos", `{"title":"Task","recurrence":{"frequency":"daily","interval":1}}`, 422)
	call("POST", "/todos", `{"title":"Task","due_at":"2026-02-01T12:00:00Z","recurrence":{"frequency":"weekly","interval":1}}`, 201)
	call("GET", "/todos?search=TASK&sort=title", "", 200)
	call("GET", "/todos?sort=bad", "", 400)
	call("POST", "/todo-views", `{"name":"Bad","filters":{"page":2}}`, 400)
	v := organizationData[map[string]any](t, call("POST", "/todo-views", `{"name":"Valid","filters":{"search":"task","sort":"created_at"}}`, 201))
	call("GET", "/todo-views", "", 200)
	data := call("GET", "/todo-views/"+v["id"].(string)+"/todos", "", 200)
	if !strings.Contains(string(data), `"frequency":"weekly"`) {
		t.Fatal(string(data))
	}
}

func TestCollaborationInvitationRaceAndRevokedRole(t *testing.T) {
	fx := newOrganizationFixture(t)
	ctx := t.Context()
	w := fx.wsA
	seedGlobalUsers(t, fx.env, "admin", "guest")
	app := fx.app
	mustOrganization(t, app.Workspaces.AddMember(ctx, organizationOwner, w, tenantports.AddMemberInput{TargetUserID: "admin", Role: "admin"}))
	var wg sync.WaitGroup
	results := make(chan error, 4)
	for range 4 {
		wg.Go(func() {
			_, e := app.Inbox.Invite(ctx, "admin", w, "guest@example.com", "member")
			results <- e
		})
	}
	wg.Wait()
	close(results)
	successes := 0
	for e := range results {
		if e == nil {
			successes++
		} else if !apperrors.Is(e, tenant.ErrPending) {
			t.Fatal(e)
		}
	}
	if successes != 1 {
		t.Fatal(successes)
	}
	page, e := app.Inbox.ListInvitations(ctx, "guest", "", 1, 10)
	checkCollab(t, e)
	if page.Count != 1 {
		t.Fatal(page)
	}
	id := page.Items[0].ID
	mustOrganization(t, app.Workspaces.ChangeMemberRole(ctx, organizationOwner, w, "admin", "member"))
	if _, e = app.Inbox.ResolveInvitation(ctx, "guest", w, id, "accepted"); !apperrors.Is(e, tenant.ErrInvitationClosed) {
		t.Fatal(e)
	}
	mustOrganization(t, app.Workspaces.RemoveMember(ctx, organizationOwner, w, "admin"))
	page, e = app.Inbox.ListInvitations(ctx, "guest", "", 1, 10)
	checkCollab(t, e)
	if page.Count != 0 {
		t.Fatal(page)
	}
}

func TestCollaborationIsolationAndReadiness(t *testing.T) {
	fx := newOrganizationFixture(t)
	ctx := t.Context()
	_, e := fx.app.Views.SaveView(ctx, organizationOwner, fx.wsA, "", ports.View{Name: "Shared", Shared: true})
	checkCollab(t, e)
	mustOrganization(t, fx.app.Todo.Create(ctx, organizationOwner, fx.wsA, ports.TodoInput{Title: "Example", Completed: true}))
	uow := store.NewUnitOfWork(fx.env.RuntimeDB)
	for _, access := range []core.Access{{ActorID: organizationOwner, TenantID: fx.wsA}, {ActorID: organizationOther, TenantID: fx.wsB}} {
		checkCollab(t, inTenant(ctx, uow, access, func(tx context.Context) error {
			db, _, err := store.Work(tx, uow.DB())
			if err != nil {
				return err
			}
			for _, table := range []string{"todo_activities", "todo_views"} {
				var count int64
				if err = db.Table(table).Count(&count).Error; err != nil {
					return err
				}
				if (access.TenantID == fx.wsA && count != 1) || (access.TenantID == fx.wsB && count != 0) {
					t.Errorf("%s scope %s count %d", table, access.TenantID, count)
				}
			}
			return nil
		}))
	}
	checkCollab(t, fx.env.MigratorDB.Exec("DROP INDEX occurrence_once").Error)
	if database.VerifyTenantSchemaReady(ctx, fx.env.RuntimeDB) == nil {
		t.Fatal("started without occurrence uniqueness")
	}
}
