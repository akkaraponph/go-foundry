//go:build integration

package integration_test

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"go-foundry/internal/adapters/bootstrap"
	"go-foundry/internal/platform/database"
)

var userIDLineRe = regexp.MustCompile(`user_id=([^\s]+)`)

func repoRoot(t *testing.T) string {
	t.Helper()
	wd, err := os.Getwd()
	if err != nil {
		t.Fatalf("getwd: %v", err)
	}
	return filepath.Clean(filepath.Join(wd, "..", ".."))
}

func buildCLIBinary(t *testing.T, name, pkg string) string {
	t.Helper()
	bin := filepath.Join(t.TempDir(), name)
	cmd := exec.CommandContext(t.Context(), "go", "build", "-o", bin, pkg)
	cmd.Dir = repoRoot(t)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("go build %s: %v\n%s", pkg, err, out)
	}
	return bin
}

func runCLIBinary(t *testing.T, bin string, env []string, args ...string) (int, string, string) {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), bin, args...)
	cmd.Dir = repoRoot(t)
	baseEnv := []string{
		"PATH=" + os.Getenv("PATH"),
		"HOME=" + os.Getenv("HOME"),
		"TMPDIR=" + os.TempDir(),
		"APP_ENV_FILE=/dev/null",
	}
	cmd.Env = append(baseEnv, env...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	code := 0
	if err != nil {
		if exitErr, ok := err.(*exec.ExitError); ok {
			code = exitErr.ExitCode()
		} else {
			t.Fatalf("exec %s: %v", bin, err)
		}
	}
	return code, stdout.String(), stderr.String()
}

func loopbackDSN(t *testing.T, rawDSN, user, password, dbName string) string {
	t.Helper()
	u, err := url.Parse(rawDSN)
	if err != nil {
		t.Fatalf("parse base DSN: %v", err)
	}
	port := u.Port()
	if port == "" {
		port = "5432"
	}
	u.Host = "127.0.0.1:" + port
	u.User = url.UserPassword(user, password)
	u.Path = "/" + dbName
	return u.String()
}

func TestT1T2T3_MigrateDBSetupAndDevTokenEndToEnd(t *testing.T) {
	baseAdminDSN := adminDSN(t)
	ctx := t.Context()

	adminRootDB, err := database.Open(ctx, database.PoolConfig{DSN: baseAdminDSN, MaxOpenConns: 4, MaxIdleConns: 2})
	if err != nil {
		t.Fatalf("open admin DB: %v", err)
	}
	adminRootSQL, err := adminRootDB.DB()
	if err != nil {
		t.Fatalf("admin sql.DB: %v", err)
	}
	t.Cleanup(func() { _ = adminRootSQL.Close() })

	parsedAdmin, err := url.Parse(baseAdminDSN)
	if err != nil {
		t.Fatalf("parse admin DSN: %v", err)
	}
	adminUser := parsedAdmin.User.Username()
	adminPass, _ := parsedAdmin.User.Password()

	suffix := strings.ToLower(rand.Text()[:10])
	dbName := "local_boot_" + suffix
	migRole := "mig_boot_" + suffix
	runRole := "app_boot_" + suffix
	replRole := "cdc_boot_" + suffix
	migPass := "MigSecret_" + rand.Text()
	runPass := "RunSecret_" + rand.Text()
	replPass := "ReplSecret_" + rand.Text()

	if err := adminRootDB.WithContext(ctx).Exec(fmt.Sprintf(`CREATE DATABASE %s OWNER %s`, dbName, adminUser)).Error; err != nil {
		t.Fatalf("create fresh database: %v", err)
	}
	t.Cleanup(func() {
		cleanCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_ = adminRootDB.WithContext(cleanCtx).Exec(
			"SELECT pg_terminate_backend(pid) FROM pg_stat_activity WHERE datname = ? AND pid <> pg_backend_pid()",
			dbName,
		).Error
		_ = adminRootDB.WithContext(cleanCtx).Exec(fmt.Sprintf(`DROP DATABASE IF EXISTS %s`, dbName)).Error
		_ = adminRootDB.WithContext(cleanCtx).Exec(fmt.Sprintf(`DROP ROLE IF EXISTS %s`, runRole)).Error
		_ = adminRootDB.WithContext(cleanCtx).Exec(fmt.Sprintf(`DROP ROLE IF EXISTS %s`, migRole)).Error
		_ = adminRootDB.WithContext(cleanCtx).Exec(fmt.Sprintf(`DROP ROLE IF EXISTS %s`, replRole)).Error
	})

	localAdminDSN := loopbackDSN(t, baseAdminDSN, adminUser, adminPass, dbName)
	localMigDSN := loopbackDSN(t, baseAdminDSN, migRole, migPass, dbName)
	localRunDSN := loopbackDSN(t, baseAdminDSN, runRole, runPass, dbName)
	localReplDSN := loopbackDSN(t, baseAdminDSN, replRole, replPass, dbName)

	migrateBin := buildCLIBinary(t, "migrate", "./cmd/migrate")
	dbsetupBin := buildCLIBinary(t, "dbsetup", "./cmd/tools/dbsetup")
	devtokenBin := buildCLIBinary(t, "devtoken", "./cmd/tools/devtoken")

	// 1. T1: Missing DSN and wrong credentials fail nonzero without leaking secrets.
	code, out, errOut := runCLIBinary(t, migrateBin, nil)
	if code == 0 || !strings.Contains(errOut, "MIGRATION_DATABASE_DSN") {
		t.Fatalf("migrate without DSN: code=%d stdout=%q stderr=%q", code, out, errOut)
	}

	wrongPass := "WrongSecret_" + rand.Text()
	badMigDSN := loopbackDSN(t, baseAdminDSN, migRole, wrongPass, dbName)
	code, out, errOut = runCLIBinary(t, migrateBin, []string{"MIGRATION_DATABASE_DSN=" + badMigDSN})
	if code == 0 || strings.Contains(out+errOut, wrongPass) {
		t.Fatalf("migrate with bad credentials: code=%d leaked=%t out=%q err=%q", code, strings.Contains(out+errOut, wrongPass), out, errOut)
	}

	// 2. T2: Fresh local bootstrap creates roles, runs migrations as migrator, configures grants, and verifies readiness.
	setupEnv := []string{
		"LOCAL_DB_ADMIN_DSN=" + localAdminDSN,
		"MIGRATION_DATABASE_DSN=" + localMigDSN,
		"APP_DATABASE_DSN=" + localRunDSN,
		"CDC_REPLICATION_DSN=" + localReplDSN,
	}
	code, out, errOut = runCLIBinary(t, dbsetupBin, setupEnv)
	if code != 0 {
		t.Fatalf("dbsetup initial run failed: code=%d stdout=%q stderr=%q", code, out, errOut)
	}
	for _, secret := range []string{adminPass, migPass, runPass, replPass} {
		if secret != "" && strings.Contains(out+errOut, secret) {
			t.Fatalf("dbsetup output leaked secret")
		}
	}
	if !strings.Contains(out, "created=true") {
		t.Fatalf("dbsetup initial stdout = %q, want created=true", out)
	}
	targetAdminDB, err := database.Open(ctx, database.PoolConfig{DSN: localAdminDSN, MaxOpenConns: 2, MaxIdleConns: 1})
	if err != nil {
		t.Fatalf("open target database admin connection: %v", err)
	}
	targetAdminSQL, err := targetAdminDB.DB()
	if err != nil {
		t.Fatalf("target admin sql.DB: %v", err)
	}
	t.Cleanup(func() { _ = targetAdminSQL.Close() })
	var replicationRole struct {
		Login       bool `gorm:"column:rolcanlogin"`
		Replication bool `gorm:"column:rolreplication"`
		Superuser   bool `gorm:"column:rolsuper"`
		BypassRLS   bool `gorm:"column:rolbypassrls"`
		TableAccess bool `gorm:"column:table_access"`
		SchemaUsage bool `gorm:"column:schema_usage"`
		CDCMetadata bool `gorm:"column:cdc_metadata"`
	}
	if err := targetAdminDB.WithContext(ctx).Raw(`
		SELECT r.rolcanlogin, r.rolreplication, r.rolsuper, r.rolbypassrls,
		       has_table_privilege(r.rolname, 'public.outbox_events', 'SELECT') OR
		       has_table_privilege(r.rolname, 'public.outbox_events', 'INSERT') OR
		       has_table_privilege(r.rolname, 'public.outbox_events', 'UPDATE') OR
		       has_table_privilege(r.rolname, 'public.outbox_events', 'DELETE') AS table_access,
		       has_schema_privilege(r.rolname, 'public', 'USAGE') AS schema_usage,
		       has_schema_privilege(r.rolname, 'pgstream', 'USAGE') AND
		       has_schema_privilege(r.rolname, 'pgstream', 'CREATE') AS cdc_metadata
		FROM pg_roles r WHERE r.rolname = ?
	`, replRole).Scan(&replicationRole).Error; err != nil {
		t.Fatal(err)
	}
	if !replicationRole.Login || !replicationRole.Replication || replicationRole.Superuser || replicationRole.BypassRLS || replicationRole.TableAccess || replicationRole.SchemaUsage || !replicationRole.CDCMetadata {
		t.Fatalf("CDC role privileges = %+v, want LOGIN REPLICATION with isolated pgstream metadata schema and no public schema/table access", replicationRole)
	}

	// 3. T1 standalone rerun on already-migrated DB applies 0 new Goose migrations.
	code, out, errOut = runCLIBinary(t, migrateBin, []string{"MIGRATION_DATABASE_DSN=" + localMigDSN})
	if code != 0 || !strings.Contains(out, "applied 0 goose migration(s)") {
		t.Fatalf("migrate repeat run: code=%d stdout=%q stderr=%q", code, out, errOut)
	}

	// 4. T3: Provision local user via devtoken (without printing token), verify duplicate behavior, then issue token on explicit flag.
	jwtEnv := []string{
		"APP_DATABASE_DSN=" + localRunDSN,
		"APP_JWT_ISSUER=go-foundry-local",
		"APP_JWT_AUDIENCE=go-foundry-api",
		"APP_JWT_SECRET=" + testJWTSecret,
	}
	code, out, errOut = runCLIBinary(t, devtokenBin, jwtEnv, "-name", "Alice Smoke", "-email", "alice.smoke@example.com")
	if code != 0 {
		t.Fatalf("devtoken create user failed: code=%d stdout=%q stderr=%q", code, out, errOut)
	}
	if strings.Contains(out+errOut, testJWTSecret) || strings.Contains(out+errOut, runPass) || strings.Contains(out, "eyJ") {
		t.Fatalf("devtoken without -print-token leaked secret or JWT: stdout=%q stderr=%q", out, errOut)
	}
	m := userIDLineRe.FindStringSubmatch(out)
	if len(m) != 2 {
		t.Fatalf("could not parse user_id from %q", out)
	}
	aliceID := m[1]

	// Duplicate email fails cleanly with remediation hint.
	code, _, errOut = runCLIBinary(t, devtokenBin, jwtEnv, "-name", "Alice Dup", "-email", "ALICE.SMOKE@example.com")
	if code == 0 || !strings.Contains(errOut, "-user-id") {
		t.Fatalf("devtoken duplicate email: code=%d stderr=%q, want nonzero with -user-id hint", code, errOut)
	}

	// Explicit -print-token outputs raw bearer token on stdout.
	code, out, errOut = runCLIBinary(t, devtokenBin, jwtEnv, "-user-id", aliceID, "-print-token", "-ttl=10m")
	if code != 0 {
		t.Fatalf("devtoken -print-token failed: code=%d stdout=%q stderr=%q", code, out, errOut)
	}
	aliceToken := strings.TrimSpace(out)
	if strings.Count(aliceToken, ".") != 2 {
		t.Fatalf("expected compact JWT on stdout, got %q", aliceToken)
	}

	// Create second user + token in one step for cross-tenant 404 verification.
	code, out, errOut = runCLIBinary(t, devtokenBin, jwtEnv, "-name", "Bob Outsider", "-email", "bob.smoke@example.com", "-print-token")
	if code != 0 {
		t.Fatalf("devtoken bob failed: code=%d stdout=%q stderr=%q", code, out, errOut)
	}
	bobToken := strings.TrimSpace(out)

	// 5. T3 HTTP smoke checks against BuildAPI using runtime DSN + issued tokens.
	cfg := newTenantConfig(localRunDSN)
	cfg.JWT.Issuer = "go-foundry-local"
	cfg.JWT.Audience = "go-foundry-api"
	app, err := bootstrap.BuildAPI(ctx, cfg, nil)
	if err != nil {
		t.Fatalf("BuildAPI: %v", err)
	}
	t.Cleanup(func() { _ = app.Shutdown() })

	callHTTP := func(method, path, token, body string, want int) []byte {
		t.Helper()
		var r io.Reader
		if body != "" {
			r = strings.NewReader(body)
		}
		req := httptest.NewRequest(method, path, r)
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		if body != "" {
			req.Header.Set("Content-Type", "application/json")
		}
		resp, reqErr := app.Test(req)
		if reqErr != nil {
			t.Fatalf("%s %s: %v", method, path, reqErr)
		}
		defer resp.Body.Close()
		raw, _ := io.ReadAll(resp.Body)
		if resp.StatusCode != want {
			t.Fatalf("%s %s = %d (%s), want %d", method, path, resp.StatusCode, raw, want)
		}
		return raw
	}

	callHTTP(http.MethodGet, "/health", "", "", http.StatusOK)
	callHTTP(http.MethodGet, "/health", "", "", http.StatusOK)
	callHTTP(http.MethodGet, "/readyz", "", "", http.StatusOK)
	callHTTP(http.MethodGet, "/workspaces", "", "", http.StatusUnauthorized)
	callHTTP(http.MethodGet, "/workspaces", "invalid.jwt.token", "", http.StatusUnauthorized)

	wsRaw := callHTTP(http.MethodPost, "/workspaces", aliceToken, `{"name":"Smoke Workspace"}`, http.StatusCreated)
	var wsResp struct {
		Data struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	if err := json.Unmarshal(wsRaw, &wsResp); err != nil || wsResp.Data.ID == "" {
		t.Fatalf("unmarshal workspace: %v (%s)", err, wsRaw)
	}
	wsID := wsResp.Data.ID

	todoRaw := callHTTP(http.MethodPost, "/workspaces/"+wsID+"/todos", aliceToken, `{"title":"Ship T3","description":"Verify smoke"}`, http.StatusCreated)
	var todoResp struct {
		Data struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	if err := json.Unmarshal(todoRaw, &todoResp); err != nil || todoResp.Data.ID == "" {
		t.Fatalf("unmarshal todo: %v (%s)", err, todoRaw)
	}
	todoID := todoResp.Data.ID

	callHTTP(http.MethodGet, "/workspaces/"+wsID+"/todos/"+todoID, aliceToken, "", http.StatusOK)
	callHTTP(http.MethodPut, "/workspaces/"+wsID+"/todos/"+todoID, aliceToken, `{"title":"Ship T3","description":"Verified","completed":true}`, http.StatusOK)
	// Cross-tenant denial: Bob receives 404 on Alice's workspace and todo.
	callHTTP(http.MethodGet, "/workspaces/"+wsID+"/todos/"+todoID, bobToken, "", http.StatusNotFound)

	// 6. T2 idempotency & data preservation: re-running dbsetup preserves existing users, workspaces, and todos!
	code, out, errOut = runCLIBinary(t, dbsetupBin, setupEnv)
	if code != 0 || !strings.Contains(out, "created=false") {
		t.Fatalf("dbsetup idempotent rerun failed: code=%d stdout=%q stderr=%q", code, out, errOut)
	}
	callHTTP(http.MethodGet, "/workspaces/"+wsID+"/todos/"+todoID, aliceToken, "", http.StatusOK)

	// 7. T2 password non-rotation: supplying a different password for an existing role fails without rotating it.
	rotatedAttemptPass := "AttemptRotate_" + rand.Text()
	mismatchEnv := []string{
		"LOCAL_DB_ADMIN_DSN=" + localAdminDSN,
		"MIGRATION_DATABASE_DSN=" + loopbackDSN(t, baseAdminDSN, migRole, rotatedAttemptPass, dbName),
		"APP_DATABASE_DSN=" + localRunDSN,
	}
	code, out, errOut = runCLIBinary(t, dbsetupBin, mismatchEnv)
	if code == 0 || strings.Contains(out+errOut, rotatedAttemptPass) || strings.Contains(out+errOut, migPass) {
		t.Fatalf("dbsetup with mismatched existing role password: code=%d out=%q err=%q", code, out, errOut)
	}
	// Original migrator password still works.
	code, _, errOut = runCLIBinary(t, migrateBin, []string{"MIGRATION_DATABASE_DSN=" + localMigDSN})
	if code != 0 {
		t.Fatalf("original migrator password broken after failed dbsetup: %q", errOut)
	}
}

func TestT2_DBSetupDetectsOwnershipAndRoleConflictsWithoutMutatingData(t *testing.T) {
	baseAdminDSN := adminDSN(t)
	ctx := t.Context()

	adminRootDB, err := database.Open(ctx, database.PoolConfig{DSN: baseAdminDSN, MaxOpenConns: 4, MaxIdleConns: 2})
	if err != nil {
		t.Fatalf("open admin DB: %v", err)
	}
	adminRootSQL, err := adminRootDB.DB()
	if err != nil {
		t.Fatalf("admin sql.DB: %v", err)
	}
	t.Cleanup(func() { _ = adminRootSQL.Close() })

	parsedAdmin, err := url.Parse(baseAdminDSN)
	if err != nil {
		t.Fatalf("parse admin DSN: %v", err)
	}
	adminUser := parsedAdmin.User.Username()
	adminPass, _ := parsedAdmin.User.Password()

	suffix := strings.ToLower(rand.Text()[:10])
	dbName := "local_conflict_" + suffix
	migRole := "mig_conf_" + suffix
	runRole := "app_conf_" + suffix
	migPass := "MigConf_" + rand.Text()
	runPass := "RunConf_" + rand.Text()

	if err := adminRootDB.WithContext(ctx).Exec(fmt.Sprintf(`CREATE DATABASE %s OWNER %s`, dbName, adminUser)).Error; err != nil {
		t.Fatalf("create conflict database: %v", err)
	}
	t.Cleanup(func() {
		cleanCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_ = adminRootDB.WithContext(cleanCtx).Exec(
			"SELECT pg_terminate_backend(pid) FROM pg_stat_activity WHERE datname = ? AND pid <> pg_backend_pid()",
			dbName,
		).Error
		_ = adminRootDB.WithContext(cleanCtx).Exec(fmt.Sprintf(`DROP DATABASE IF EXISTS %s`, dbName)).Error
		_ = adminRootDB.WithContext(cleanCtx).Exec(fmt.Sprintf(`DROP ROLE IF EXISTS %s`, runRole)).Error
		_ = adminRootDB.WithContext(cleanCtx).Exec(fmt.Sprintf(`DROP ROLE IF EXISTS %s`, migRole)).Error
	})

	localAdminDSN := loopbackDSN(t, baseAdminDSN, adminUser, adminPass, dbName)
	localMigDSN := loopbackDSN(t, baseAdminDSN, migRole, migPass, dbName)
	localRunDSN := loopbackDSN(t, baseAdminDSN, runRole, runPass, dbName)

	targetAdminDB, err := database.Open(ctx, database.PoolConfig{DSN: localAdminDSN, MaxOpenConns: 2, MaxIdleConns: 1})
	if err != nil {
		t.Fatalf("open target admin DB: %v", err)
	}
	targetAdminSQL, _ := targetAdminDB.DB()
	t.Cleanup(func() { _ = targetAdminSQL.Close() })

	// Seed an existing table owned by adminUser (conflicting with migrator ownership) with user data.
	if err := targetAdminDB.WithContext(ctx).Exec(`CREATE TABLE public.legacy_local_notes (id text PRIMARY KEY); INSERT INTO public.legacy_local_notes VALUES ('keep-me');`).Error; err != nil {
		t.Fatalf("seed conflicting table: %v", err)
	}

	dbsetupBin := buildCLIBinary(t, "dbsetup", "./cmd/tools/dbsetup")
	setupEnv := []string{
		"LOCAL_DB_ADMIN_DSN=" + localAdminDSN,
		"MIGRATION_DATABASE_DSN=" + localMigDSN,
		"APP_DATABASE_DSN=" + localRunDSN,
	}
	code, _, errOut := runCLIBinary(t, dbsetupBin, setupEnv)
	if code == 0 || !strings.Contains(errOut, "ownership conflict") {
		t.Fatalf("expected ownership conflict failure, got code=%d stderr=%q", code, errOut)
	}

	// Verify existing row was preserved untouched.
	var preserved int64
	if err := targetAdminDB.WithContext(ctx).Raw(`SELECT count(*) FROM public.legacy_local_notes WHERE id = 'keep-me'`).Scan(&preserved).Error; err != nil || preserved != 1 {
		t.Fatalf("existing data lost or unreadable: count=%d err=%v", preserved, err)
	}

	// Drop the conflicting table, then create a BYPASSRLS runtime role and verify role conflict detection.
	if err := targetAdminDB.WithContext(ctx).Exec(`DROP TABLE public.legacy_local_notes`).Error; err != nil {
		t.Fatalf("drop conflicting table: %v", err)
	}
	if err := targetAdminDB.WithContext(ctx).Exec(fmt.Sprintf(`CREATE ROLE %s LOGIN PASSWORD '%s' BYPASSRLS`, runRole, runPass)).Error; err != nil {
		t.Fatalf("create bypassrls role: %v", err)
	}
	code, _, errOut = runCLIBinary(t, dbsetupBin, setupEnv)
	if code == 0 || !strings.Contains(errOut, "role conflict") || !strings.Contains(errOut, "BYPASSRLS") {
		t.Fatalf("expected BYPASSRLS role conflict, got code=%d stderr=%q", code, errOut)
	}
}
