//go:build integration

package integration_test

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	readingpg "golang-hexagonal-base/internal/modules/reading_list/adapters/postgres"
	readingdomain "golang-hexagonal-base/internal/modules/reading_list/domain"
	tenantpg "golang-hexagonal-base/internal/modules/tenant/adapters/repository"
	tenant "golang-hexagonal-base/internal/modules/tenant/domain"
	tenantports "golang-hexagonal-base/internal/modules/tenant/ports"
	tenantservices "golang-hexagonal-base/internal/modules/tenant/services"
	"golang-hexagonal-base/internal/platform/database"
	"golang-hexagonal-base/internal/platform/database/store"
	apperrors "golang-hexagonal-base/internal/shared/errors"
	"golang-hexagonal-base/internal/shared/serviceopt"
)

func seedGlobalUsers(t *testing.T, env testDBEnv, userIDs ...string) {
	t.Helper()
	ctx := t.Context()
	for i, uid := range userIDs {
		if err := env.MigratorDB.WithContext(ctx).Exec(
			`INSERT INTO users (id, name, email, created_at) VALUES (?, ?, ?, '2026-12-03T00:00:00Z')`,
			uid,
			"User "+uid,
			uid+"@example.com",
		).Error; err != nil {
			t.Fatalf("seed user %d (%s): %v", i, uid, err)
		}
	}
}

func TestV2_WorkspaceLifecycleAndConcurrentOwnershipInvariants(t *testing.T) {
	env := newIsolatedDB(t, true)
	ctx := t.Context()
	seedGlobalUsers(t, env, "u-owner", "u-admin", "u-member-a", "u-member-b")

	tx := store.NewUnitOfWork(env.RuntimeDB)
	repo := tenantpg.NewRepository(tx)
	svc := tenantservices.NewTenantService(repo, tx)

	// Failed creation leaves zero orphan rows in PostgreSQL.
	errBoom := errors.New("abort workspace creation")
	err := tx.UnitOfWork(ctx, func(txCtx context.Context) error {
		ws, wErr := tenant.NewWorkspace("ws-orphan", "Orphan", time.Now())
		if wErr != nil {
			return wErr
		}
		if cErr := repo.CreateWorkspace(txCtx, ws, tenant.Membership{
			TenantID:  ws.ID,
			UserID:    "u-owner",
			Role:      tenant.RoleOwner,
			Status:    tenant.StatusActive,
			CreatedAt: ws.CreatedAt,
		}); cErr != nil {
			return cErr
		}
		return errBoom
	})
	if !errors.Is(err, errBoom) {
		t.Fatalf("UnitOfWork rollback = %v, want errBoom", err)
	}
	var orphanCount int64
	if err := env.MigratorDB.WithContext(ctx).Raw(`SELECT count(*) FROM tenants WHERE id = 'ws-orphan'`).Scan(&orphanCount).Error; err != nil {
		t.Fatal(err)
	}
	if orphanCount != 0 {
		t.Fatalf("orphan tenants after rollback = %d, want 0", orphanCount)
	}

	// Create workspace and verify role deny/allow matrix.
	created, err := svc.CreateWorkspace(ctx, "u-owner", "Core Workspace").Get()
	if err != nil {
		t.Fatalf("CreateWorkspace: %v", err)
	}
	wsID := created.Workspace.ID

	if _, err := svc.AddMember(ctx, "u-owner", wsID, tenantports.AddMemberInput{
		TargetUserID: "u-admin",
		Role:         "admin",
	}).Get(); err != nil {
		t.Fatalf("owner add admin: %v", err)
	}
	if _, err := svc.AddMember(ctx, "u-admin", wsID, tenantports.AddMemberInput{
		TargetUserID: "u-member-a",
		Role:         "member",
	}).Get(); err != nil {
		t.Fatalf("admin add member-a: %v", err)
	}
	if _, err := svc.AddMember(ctx, "u-admin", wsID, tenantports.AddMemberInput{
		TargetUserID: "u-member-b",
		Role:         "member",
	}).Get(); err != nil {
		t.Fatalf("admin add member-b: %v", err)
	}

	// Duplicate active add maps to 409 conflict.
	if _, err := svc.AddMember(ctx, "u-owner", wsID, tenantports.AddMemberInput{
		TargetUserID: "u-member-a",
		Role:         "member",
	}).Get(); !apperrors.Is(err, tenant.ErrMemberAlreadyExists) {
		t.Fatalf("duplicate add = %v, want ErrMemberAlreadyExists", err)
	}

	// Admins cannot promote members to admin or add admins.
	if _, err := svc.ChangeMemberRole(ctx, "u-admin", wsID, "u-member-a", "admin").Get(); !apperrors.Is(err, tenant.ErrPermissionDenied) {
		t.Fatalf("admin promote member = %v, want ErrPermissionDenied", err)
	}
	// Members cannot add or remove members.
	if _, err := svc.RemoveMember(ctx, "u-member-a", wsID, "u-member-b").Get(); !apperrors.Is(err, tenant.ErrPermissionDenied) {
		t.Fatalf("member remove = %v, want ErrPermissionDenied", err)
	}

	// Concurrent ownership transfer vs member removal AND concurrent double ownership transfer
	// across 20 iterations must ALWAYS preserve exactly 1 active owner.
	for iter := range 20 {
		wsRes, err := svc.CreateWorkspace(ctx, "u-owner", "Race WS").Get()
		if err != nil {
			t.Fatalf("iter %d CreateWorkspace: %v", iter, err)
		}
		raceWS := wsRes.Workspace.ID
		for _, uid := range []tenant.UserID{"u-member-a", "u-member-b"} {
			if _, err := svc.AddMember(ctx, "u-owner", raceWS, tenantports.AddMemberInput{
				TargetUserID: uid,
				Role:         "member",
			}).Get(); err != nil {
				t.Fatalf("iter %d add %s: %v", iter, uid, err)
			}
		}

		start := make(chan struct{})
		var wg sync.WaitGroup
		wg.Go(func() {
			<-start
			_, _ = svc.TransferOwnership(ctx, "u-owner", raceWS, "u-member-a").Get()
		})
		wg.Go(func() {
			<-start
			if iter%2 == 0 {
				_, _ = svc.RemoveMember(ctx, "u-owner", raceWS, "u-member-a").Get()
			} else {
				_, _ = svc.TransferOwnership(ctx, "u-owner", raceWS, "u-member-b").Get()
			}
		})
		close(start)
		wg.Wait()

		var activeOwners int64
		if err := env.MigratorDB.WithContext(ctx).Raw(
			`SELECT count(*) FROM tenant_memberships WHERE tenant_id = ? AND role = 'owner' AND status = 'active'`,
			string(raceWS),
		).Scan(&activeOwners).Error; err != nil {
			t.Fatalf("iter %d count owners: %v", iter, err)
		}
		if activeOwners != 1 {
			t.Fatalf("iter %d active owners = %d, want 1", iter, activeOwners)
		}
	}
}

func TestV3_PostgreSQLTenantScopingRLSAndSingleConnectionReuse(t *testing.T) {
	env := newIsolatedDB(t, true)
	ctx := t.Context()

	if env.MigratorDSN == env.RuntimeDSN {
		t.Fatal("privileged migration credentials must be separate from runtime credentials")
	}
	seedGlobalUsers(t, env, "u-a", "u-b")

	// Open a single-connection runtime pool (MaxOpenConns=1, MaxIdleConns=1)
	// so every transaction reuses the exact same PostgreSQL session.
	singlePoolDB, err := database.Open(ctx, database.PoolConfig{
		DSN:          env.RuntimeDSN,
		MaxOpenConns: 1,
		MaxIdleConns: 1,
	})
	if err != nil {
		t.Fatalf("open single-conn runtime pool: %v", err)
	}
	t.Cleanup(func() {
		if sqlDB, err := singlePoolDB.DB(); err == nil {
			_ = sqlDB.Close()
		}
	})

	controlTx := store.NewUnitOfWork(singlePoolDB)
	tenantRepo := tenantpg.NewRepository(controlTx)
	tenantSvc := tenantservices.NewTenantService(tenantRepo, controlTx)

	wsA, err := tenantSvc.CreateWorkspace(ctx, "u-a", "Workspace A").Get()
	if err != nil {
		t.Fatalf("create wsA: %v", err)
	}
	wsB, err := tenantSvc.CreateWorkspace(ctx, "u-b", "Workspace B").Get()
	if err != nil {
		t.Fatalf("create wsB: %v", err)
	}
	accessA := tenant.Access{TenantID: wsA.Workspace.ID, ActorID: "u-a"}
	accessB := tenant.Access{TenantID: wsB.Workspace.ID, ActorID: "u-b"}

	scopedTx := store.NewUnitOfWork(singlePoolDB)
	rlRepo := readingpg.NewRepository(scopedTx)

	itemA, err := readingdomain.NewItem("item-a", "Go Blog", "https://go.dev/blog", false, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	itemB, err := readingdomain.NewItem("item-b", "PG Manual", "https://www.postgresql.org/docs/", true, time.Now())
	if err != nil {
		t.Fatal(err)
	}

	if err := inTenant(ctx, scopedTx, accessA, func(txCtx context.Context) error {
		return rlRepo.CreateReadingListItem(txCtx, accessA.TenantID, itemA)
	}); err != nil {
		t.Fatalf("Create itemA in WithinTenant: %v", err)
	}
	if err := inTenant(ctx, scopedTx, accessB, func(txCtx context.Context) error {
		return rlRepo.CreateReadingListItem(txCtx, accessB.TenantID, itemB)
	}); err != nil {
		t.Fatalf("Create itemB in WithinTenant: %v", err)
	}

	// 1. Repository calls without WithinTenant or with mismatched tenantID are rejected
	// rather than falling back to the root connection.
	if _, err := rlRepo.GetReadingListItemByID(ctx, accessA.TenantID, itemA.ID); !errors.Is(err, serviceopt.ErrMissingTenantScope) {
		t.Fatalf("unscoped repo GetByID = %v, want ErrMissingTenantScope", err)
	}
	if err := inTenant(ctx, scopedTx, accessA, func(txCtx context.Context) error {
		_, mErr := rlRepo.GetReadingListItemByID(txCtx, accessB.TenantID, itemB.ID)
		return mErr
	}); !errors.Is(err, serviceopt.ErrMismatchedTenantScope) {
		t.Fatalf("mismatched repo GetByID = %v, want ErrMismatchedTenantScope", err)
	}
	if err := inTenant(ctx, scopedTx, tenant.Access{TenantID: " ", ActorID: "u-a"}, func(context.Context) error {
		return nil
	}); !errors.Is(err, serviceopt.ErrInvalidTenantScope) {
		t.Fatalf("blank access WithinTenant = %v, want ErrInvalidTenantScope", err)
	}

	// 2. Unscoped direct SQL on the single pooled runtime connection sees 0 rows across all 3 tables,
	// and unscoped direct SQL INSERT fails RLS WITH CHECK!
	for _, table := range []string{"reading_list_items", "todos", "journal_entries"} {
		var visible int64
		if err := singlePoolDB.WithContext(ctx).Raw("SELECT count(*) FROM " + table).Scan(&visible).Error; err != nil {
			t.Fatalf("unscoped SELECT on %s: %v", table, err)
		}
		if visible != 0 {
			t.Fatalf("unscoped SELECT on %s saw %d rows, want 0", table, visible)
		}
	}
	if err := singlePoolDB.WithContext(ctx).Exec(
		`INSERT INTO reading_list_items (id, tenant_id, title, url, read, created_at) VALUES ('unscoped-1', ?, 'Bad', 'https://example.com', false, now())`,
		string(accessA.TenantID),
	).Error; err == nil {
		t.Fatal("unscoped direct SQL INSERT succeeded, want RLS WITH CHECK denial")
	}

	// 3. Direct SQL inside WithinTenant(accessA) cannot read, update, delete, or insert rows for tenantB!
	err = inTenant(ctx, scopedTx, accessA, func(txCtx context.Context) error {
		txHandle, _, sErr := store.Work(txCtx, singlePoolDB)
		if sErr != nil {
			return sErr
		}
		var foreignCount int64
		if qErr := txHandle.Raw(`SELECT count(*) FROM reading_list_items WHERE id = ?`, itemB.ID).Scan(&foreignCount).Error; qErr != nil {
			return qErr
		}
		if foreignCount != 0 {
			t.Fatalf("direct SQL under tenant A saw %d rows of tenant B, want 0", foreignCount)
		}
		upd := txHandle.Exec(`UPDATE reading_list_items SET title = 'Hacked' WHERE id = ?`, itemB.ID)
		if upd.Error != nil {
			return upd.Error
		}
		if upd.RowsAffected != 0 {
			t.Fatalf("direct SQL UPDATE under tenant A affected %d foreign rows, want 0", upd.RowsAffected)
		}
		del := txHandle.Exec(`DELETE FROM reading_list_items WHERE id = ?`, itemB.ID)
		if del.Error != nil {
			return del.Error
		}
		if del.RowsAffected != 0 {
			t.Fatalf("direct SQL DELETE under tenant A affected %d foreign rows, want 0", del.RowsAffected)
		}
		if insErr := txHandle.Exec(
			`INSERT INTO reading_list_items (id, tenant_id, title, url, read, created_at) VALUES ('forged-1', ?, 'Forged', 'https://example.com', false, now())`,
			string(accessB.TenantID),
		).Error; insErr == nil {
			t.Fatal("direct SQL INSERT for foreign tenant B inside tenant A transaction succeeded, want RLS WITH CHECK failure")
		}
		return errors.New("abort after expected RLS violation")
	})
	if err == nil {
		t.Fatal("expected rollback error after RLS violation")
	}

	// 4. Verify commit, rollback, and context cancellation leave ZERO app.tenant_id setting on connection reuse!
	assertNoResidualTenantSetting := func(step string) {
		t.Helper()
		var setting *string
		if qErr := singlePoolDB.WithContext(ctx).Raw(`SELECT NULLIF(current_setting('app.tenant_id', true), '')`).Scan(&setting).Error; qErr != nil {
			t.Fatalf("%s inspect current_setting: %v", step, qErr)
		}
		if setting != nil {
			t.Fatalf("%s leaked app.tenant_id = %q on pooled connection", step, *setting)
		}
		var count int64
		if qErr := singlePoolDB.WithContext(ctx).Raw(`SELECT count(*) FROM reading_list_items`).Scan(&count).Error; qErr != nil {
			t.Fatalf("%s unscoped count: %v", step, qErr)
		}
		if count != 0 {
			t.Fatalf("%s unscoped count = %d, want 0", step, count)
		}
	}

	// After earlier commits & rollback:
	assertNoResidualTenantSetting("after rollback")

	// Commit path on single-conn pool:
	if err := inTenant(ctx, scopedTx, accessA, func(txCtx context.Context) error {
		got, gErr := rlRepo.GetReadingListItemByID(txCtx, accessA.TenantID, itemA.ID)
		if gErr != nil || got.ID != itemA.ID {
			t.Fatalf("scoped GetByID = (%+v, %v)", got, gErr)
		}
		return nil
	}); err != nil {
		t.Fatalf("commit path WithinTenant: %v", err)
	}
	assertNoResidualTenantSetting("after commit")

	// Cancellation mid-transaction on single-conn pool:
	cancelCtx, cancel := context.WithCancel(ctx)
	err = inTenant(cancelCtx, scopedTx, accessB, func(txCtx context.Context) error {
		if _, gErr := rlRepo.GetReadingListItemByID(txCtx, accessB.TenantID, itemB.ID); gErr != nil {
			return gErr
		}
		cancel()
		return nil
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled WithinTenant = %v, want context.Canceled", err)
	}
	assertNoResidualTenantSetting("after cancellation")
}
