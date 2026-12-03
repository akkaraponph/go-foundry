// Package localbootstrap provisions local-development-only PostgreSQL roles,
// runs forward schema migrations as the schema-owning migrator role, applies
// least-privilege runtime grants, and verifies non-owner RLS readiness.
//
// Do not use this package against shared or production databases; manage those
// roles and privileges through your infrastructure control plane.
package localbootstrap

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/url"
	"regexp"
	"strings"
	"time"

	"go-foundry/internal/platform/database"
	"go-foundry/internal/platform/database/migrations"

	"github.com/jackc/pgx/v5/pgconn"
	"gorm.io/gorm"
)

var (
	pgIdentifierPattern = regexp.MustCompile(`^[a-zA-Z_][a-zA-Z0-9_]{0,62}$`)
	operationalTables   = []string{
		"goose_db_version",
		"tenant_backfill_mappings",
	}
)

// Config holds the three explicit local PostgreSQL connection strings required
// to bootstrap and verify local-development role separation.
type Config struct {
	AdminDSN       string
	MigratorDSN    string
	RuntimeDSN     string
	ReplicationDSN string
}

// Result summarizes an idempotent local database bootstrap execution without
// exposing DSNs or credentials.
type Result struct {
	Database               string
	MigratorRole           string
	RuntimeRole            string
	ReplicationRole        string
	CreatedMigratorRole    bool
	CreatedRuntimeRole     bool
	CreatedReplicationRole bool
	AppliedMigrations      int
}

type parsedEndpoint struct {
	raw      string
	host     string
	port     uint16
	database string
	user     string
	password string
}

// Validate verifies that all three DSNs are present, target the same loopback
// PostgreSQL server and database, use safe distinct role identifiers, and
// supply non-placeholder passwords. Returned errors never include secrets.
func Validate(cfg Config) error {
	admin, migrator, runtime, err := parseAndValidate(cfg)
	if err != nil {
		return err
	}
	_, err = parseReplicationEndpoint(cfg, admin, migrator, runtime)
	return err
}

func parseAndValidate(cfg Config) (admin, migrator, runtime parsedEndpoint, err error) {
	secrets := []string{cfg.AdminDSN, cfg.MigratorDSN, cfg.RuntimeDSN}

	admin, err = parseEndpoint("LOCAL_DB_ADMIN_DSN", cfg.AdminDSN, secrets)
	if err != nil {
		return parsedEndpoint{}, parsedEndpoint{}, parsedEndpoint{}, err
	}
	migrator, err = parseEndpoint("MIGRATION_DATABASE_DSN", cfg.MigratorDSN, secrets)
	if err != nil {
		return parsedEndpoint{}, parsedEndpoint{}, parsedEndpoint{}, err
	}
	runtime, err = parseEndpoint("APP_DATABASE_DSN", cfg.RuntimeDSN, secrets)
	if err != nil {
		return parsedEndpoint{}, parsedEndpoint{}, parsedEndpoint{}, err
	}

	if admin.database != migrator.database || admin.database != runtime.database {
		return parsedEndpoint{}, parsedEndpoint{}, parsedEndpoint{}, errors.New(
			"LOCAL_DB_ADMIN_DSN, MIGRATION_DATABASE_DSN, and APP_DATABASE_DSN must target the same database",
		)
	}
	if !sameLocalEndpoint(admin, migrator) || !sameLocalEndpoint(admin, runtime) {
		return parsedEndpoint{}, parsedEndpoint{}, parsedEndpoint{}, errors.New(
			"LOCAL_DB_ADMIN_DSN, MIGRATION_DATABASE_DSN, and APP_DATABASE_DSN must target the same local PostgreSQL host and port",
		)
	}
	if admin.user == migrator.user || admin.user == runtime.user || migrator.user == runtime.user {
		return parsedEndpoint{}, parsedEndpoint{}, parsedEndpoint{}, errors.New(
			"admin, migrator, and runtime database roles must be distinct",
		)
	}
	return admin, migrator, runtime, nil
}

func parseEndpoint(envName, rawDSN string, secrets []string) (parsedEndpoint, error) {
	trimmed := strings.TrimSpace(rawDSN)
	if trimmed == "" {
		return parsedEndpoint{}, fmt.Errorf("CRITICAL CONFIGURATION ERROR: %s is required", envName)
	}

	// Ensure explicit credentials and host are present in the DSN itself rather
	// than silently inherited from PGUSER/PGPASSWORD/OS user defaults.
	explicitHost, explicitUser, explicitPass, explicitDB, err := inspectExplicitFields(envName, trimmed, secrets)
	if err != nil {
		return parsedEndpoint{}, err
	}

	pgCfg, err := pgconn.ParseConfig(trimmed)
	if err != nil {
		return parsedEndpoint{}, fmt.Errorf("parse %s: %s", envName, database.RedactSecrets(err.Error(), secrets...))
	}
	if !explicitHost || !isLocalHost(pgCfg.Host) {
		return parsedEndpoint{}, fmt.Errorf(
			"%s targets %q: dbsetup is for local development only (allowed hosts: 127.0.0.1, ::1, localhost)",
			envName,
			pgCfg.Host,
		)
	}
	if !explicitDB || !pgIdentifierPattern.MatchString(pgCfg.Database) {
		return parsedEndpoint{}, fmt.Errorf("%s must specify a valid PostgreSQL database identifier", envName)
	}
	if !explicitUser || !pgIdentifierPattern.MatchString(pgCfg.User) {
		return parsedEndpoint{}, fmt.Errorf("%s must specify a valid PostgreSQL role identifier", envName)
	}
	if !explicitPass || isPlaceholderPassword(pgCfg.Password) {
		return parsedEndpoint{}, fmt.Errorf("%s must specify a non-empty, non-placeholder password", envName)
	}

	return parsedEndpoint{
		raw:      trimmed,
		host:     normalizeLocalHost(pgCfg.Host),
		port:     pgCfg.Port,
		database: pgCfg.Database,
		user:     pgCfg.User,
		password: pgCfg.Password,
	}, nil
}

func inspectExplicitFields(envName, raw string, secrets []string) (hasHost, hasUser, hasPass, hasDB bool, err error) {
	if strings.HasPrefix(raw, "postgres://") || strings.HasPrefix(raw, "postgresql://") {
		u, parseErr := url.Parse(raw)
		if parseErr != nil {
			return false, false, false, false, fmt.Errorf(
				"parse %s: %s",
				envName,
				database.RedactSecrets(parseErr.Error(), secrets...),
			)
		}
		host := u.Hostname()
		if qHost := u.Query().Get("host"); host == "" && qHost != "" {
			host = qHost
		}
		var passSet bool
		var user string
		if u.User != nil {
			user = u.User.Username()
			_, passSet = u.User.Password()
		}
		dbName := strings.TrimPrefix(u.Path, "/")
		return host != "", user != "", passSet, dbName != "", nil
	}

	lower := strings.ToLower(raw)
	hasHost = strings.Contains(lower, "host=")
	hasUser = strings.Contains(lower, "user=")
	hasPass = strings.Contains(lower, "password=")
	hasDB = strings.Contains(lower, "dbname=")
	return hasHost, hasUser, hasPass, hasDB, nil
}

func isLocalHost(host string) bool {
	h := strings.TrimSpace(host)
	if h == "" {
		return false
	}
	if strings.EqualFold(h, "localhost") {
		return true
	}
	ip := net.ParseIP(h)
	return ip != nil && ip.IsLoopback()
}

func normalizeLocalHost(host string) string {
	h := strings.TrimSpace(host)
	if strings.EqualFold(h, "localhost") {
		return "loopback"
	}
	if ip := net.ParseIP(h); ip != nil && ip.IsLoopback() {
		return "loopback"
	}
	return strings.ToLower(h)
}

func sameLocalEndpoint(a, b parsedEndpoint) bool {
	return a.host == b.host && a.port == b.port
}

func isPlaceholderPassword(pw string) bool {
	trimmed := strings.TrimSpace(pw)
	if trimmed == "" {
		return true
	}
	switch strings.ToUpper(trimmed) {
	case "CHANGE_ME", "CHANGEME", "YOUR_PASSWORD", "REPLACE_ME":
		return true
	default:
		return false
	}
}

// Run provisions local migrator and runtime roles if missing, verifies there
// are no conflicting role flags or schema/table owners, executes forward
// migrations as migrator, reconciles least-privilege runtime permissions, and
// verifies runtime schema/RLS readiness.
func Run(ctx context.Context, cfg Config) (Result, error) {
	admin, migrator, runtime, err := parseAndValidate(cfg)
	if err != nil {
		return Result{}, err
	}
	replication, err := parseReplicationEndpoint(cfg, admin, migrator, runtime)
	if err != nil {
		return Result{}, err
	}
	secrets := []string{
		admin.raw, migrator.raw, runtime.raw,
		admin.password, migrator.password, runtime.password,
	}
	if replication != nil {
		secrets = append(secrets, replication.raw, replication.password)
	}
	redact := func(e error) error {
		if e == nil {
			return nil
		}
		return errors.New(database.RedactSecrets(e.Error(), secrets...))
	}

	adminDB, closeAdmin, err := openBounded(ctx, admin.raw)
	if err != nil {
		return Result{}, fmt.Errorf("connect admin database: %w", redact(err))
	}
	defer closeAdmin()

	createdMig, createdRun, err := ensureRolesAndSchema(ctx, adminDB, admin, migrator, runtime)
	if err != nil {
		return Result{}, redact(err)
	}
	createdReplication := false
	if replication != nil {
		createdReplication, err = ensureReplicationRole(ctx, adminDB, admin, *replication, migrator, runtime)
		if err != nil {
			return Result{}, redact(err)
		}
	}

	migDB, closeMig, err := openBounded(ctx, migrator.raw)
	if err != nil {
		return Result{}, fmt.Errorf(
			"connect migrator role %q (existing role passwords are never rotated automatically; verify MIGRATION_DATABASE_DSN matches the role's password): %w",
			migrator.user,
			redact(err),
		)
	}
	defer closeMig()

	if err := configureDefaultPrivileges(ctx, migDB, migrator.user, runtime.user); err != nil {
		return Result{}, redact(err)
	}

	applied, err := migrations.Run(ctx, migDB)
	if err != nil {
		return Result{}, fmt.Errorf("run migrations as %q: %w", migrator.user, redact(err))
	}
	if replication != nil {
		if err := ensureReplicationSchema(ctx, adminDB, replication.user); err != nil {
			return Result{}, redact(err)
		}
		if err := verifyReplicationPrivileges(ctx, adminDB, replication.user); err != nil {
			return Result{}, redact(err)
		}
	}

	if err := reconcileRuntimeGrants(ctx, migDB, runtime.user); err != nil {
		return Result{}, redact(err)
	}

	runDB, closeRun, err := openBounded(ctx, runtime.raw)
	if err != nil {
		return Result{}, fmt.Errorf(
			"connect runtime role %q (existing role passwords are never rotated automatically; verify APP_DATABASE_DSN matches the role's password): %w",
			runtime.user,
			redact(err),
		)
	}
	defer closeRun()

	if err := verifyRuntimePostconditions(ctx, runDB); err != nil {
		return Result{}, redact(err)
	}

	return Result{
		Database:               admin.database,
		MigratorRole:           migrator.user,
		RuntimeRole:            runtime.user,
		ReplicationRole:        roleName(replication),
		CreatedMigratorRole:    createdMig,
		CreatedRuntimeRole:     createdRun,
		CreatedReplicationRole: createdReplication,
		AppliedMigrations:      len(applied),
	}, nil
}

// pgstream --init stores its own replication metadata under schema pgstream.
// Keep those privileges isolated from the application schema and fail closed
// if an existing schema belongs to an unrelated role.
func ensureReplicationSchema(ctx context.Context, adminDB *gorm.DB, role string) error {
	var owner string
	if err := adminDB.WithContext(ctx).Raw(`
		SELECT pg_get_userbyid(nspowner) FROM pg_namespace WHERE nspname = 'pgstream'
	`).Scan(&owner).Error; err != nil {
		return fmt.Errorf("inspect pgstream schema owner: %w", err)
	}
	if owner == "" {
		if err := execFormatted(ctx, adminDB,
			`SELECT format('CREATE SCHEMA pgstream AUTHORIZATION %I', ?::text)`, role,
		); err != nil {
			return fmt.Errorf("create pgstream metadata schema: %w", err)
		}
		owner = role
	}
	if owner != role {
		return fmt.Errorf("schema ownership conflict: pgstream is owned by %q instead of CDC replication role %q", owner, role)
	}
	if err := execFormatted(ctx, adminDB,
		`SELECT format('GRANT USAGE, CREATE ON SCHEMA pgstream TO %I', ?::text)`, role,
	); err != nil {
		return fmt.Errorf("grant CDC metadata schema privileges: %w", err)
	}
	if err := execFormatted(ctx, adminDB,
		`SELECT format('ALTER ROLE %I IN DATABASE %I SET search_path = pgstream', ?::text, current_database())`, role,
	); err != nil {
		return fmt.Errorf("set CDC metadata schema search path: %w", err)
	}
	return nil
}

func roleName(endpoint *parsedEndpoint) string {
	if endpoint == nil {
		return ""
	}
	return endpoint.user
}

func parseReplicationEndpoint(cfg Config, admin, migrator, runtime parsedEndpoint) (*parsedEndpoint, error) {
	if strings.TrimSpace(cfg.ReplicationDSN) == "" {
		return nil, nil
	}
	secrets := []string{cfg.AdminDSN, cfg.MigratorDSN, cfg.RuntimeDSN, cfg.ReplicationDSN}
	replication, err := parseEndpoint("CDC_REPLICATION_DSN", cfg.ReplicationDSN, secrets)
	if err != nil {
		return nil, err
	}
	if replication.database != admin.database || !sameLocalEndpoint(admin, replication) {
		return nil, errors.New("CDC_REPLICATION_DSN must target the same local PostgreSQL server and database")
	}
	if replication.user == admin.user || replication.user == migrator.user || replication.user == runtime.user {
		return nil, errors.New("CDC replication role must be distinct from admin, migrator, and runtime roles")
	}
	return &replication, nil
}

func openBounded(ctx context.Context, dsn string) (*gorm.DB, func(), error) {
	db, err := database.Open(ctx, database.PoolConfig{
		DSN:             dsn,
		MaxOpenConns:    4,
		MaxIdleConns:    2,
		ConnMaxLifetime: 5 * time.Minute,
		ConnMaxIdleTime: time.Minute,
	})
	if err != nil {
		return nil, nil, err
	}
	sqlDB, err := db.DB()
	if err != nil {
		return nil, nil, err
	}
	return db, func() { _ = sqlDB.Close() }, nil
}

type roleState struct {
	Name        string `gorm:"column:rolname"`
	CanLogin    bool   `gorm:"column:rolcanlogin"`
	Super       bool   `gorm:"column:rolsuper"`
	CreateDB    bool   `gorm:"column:rolcreatedb"`
	CreateRole  bool   `gorm:"column:rolcreaterole"`
	BypassRLS   bool   `gorm:"column:rolbypassrls"`
	Replication bool   `gorm:"column:rolreplication"`
}

func inspectRole(ctx context.Context, db *gorm.DB, roleName string) (roleState, bool, error) {
	var rows []roleState
	if err := db.WithContext(ctx).Raw(`
		SELECT rolname, rolcanlogin, rolsuper, rolcreatedb, rolcreaterole, rolbypassrls, rolreplication
		FROM pg_roles
		WHERE rolname = ?
	`, roleName).Scan(&rows).Error; err != nil {
		return roleState{}, false, fmt.Errorf("inspect role %q: %w", roleName, err)
	}
	if len(rows) == 0 {
		return roleState{}, false, nil
	}
	return rows[0], true, nil
}

func validateExistingRole(r roleState, kind string) error {
	var violations []string
	if !r.CanLogin {
		violations = append(violations, "NOLOGIN")
	}
	if r.Super {
		violations = append(violations, "SUPERUSER")
	}
	if r.CreateDB {
		violations = append(violations, "CREATEDB")
	}
	if r.CreateRole {
		violations = append(violations, "CREATEROLE")
	}
	if r.BypassRLS {
		violations = append(violations, "BYPASSRLS")
	}
	if kind == "replication" && !r.Replication {
		violations = append(violations, "NOREPLICATION")
	}
	if kind != "replication" && r.Replication {
		violations = append(violations, "REPLICATION")
	}
	if len(violations) > 0 {
		return fmt.Errorf(
			"role conflict: existing %s role %q has incompatible attributes (%s); alter the role to LOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE NOBYPASSRLS or choose a fresh role name before retrying",
			kind,
			r.Name,
			strings.Join(violations, ", "),
		)
	}
	return nil
}

func ensureReplicationRole(ctx context.Context, adminDB *gorm.DB, admin, replication, migrator, runtime parsedEndpoint) (bool, error) {
	role, exists, err := inspectRole(ctx, adminDB, replication.user)
	if err != nil {
		return false, err
	}
	created := false
	if exists {
		if err := validateExistingRole(role, "replication"); err != nil {
			return false, err
		}
	} else {
		if err := execFormatted(ctx, adminDB,
			`SELECT format('CREATE ROLE %I LOGIN REPLICATION PASSWORD %L NOSUPERUSER NOCREATEDB NOCREATEROLE NOBYPASSRLS', ?::text, ?::text)`,
			replication.user, replication.password,
		); err != nil {
			return false, fmt.Errorf("create CDC replication role %q: %w", replication.user, err)
		}
		created = true
	}
	var conflict bool
	if err := adminDB.WithContext(ctx).Raw(`
		SELECT EXISTS (
			SELECT 1 FROM pg_auth_members m
			JOIN pg_roles r ON r.oid = m.roleid
			WHERE r.rolname = ?
		) OR pg_has_role(?, ?, 'MEMBER') OR pg_has_role(?, ?, 'MEMBER') OR
		   pg_has_role(?, ?, 'MEMBER') OR pg_has_role(?, ?, 'MEMBER')
	`, replication.user, replication.user, runtime.user, runtime.user, replication.user,
		replication.user, migrator.user, migrator.user, replication.user,
	).Scan(&conflict).Error; err != nil {
		return created, fmt.Errorf("inspect CDC replication role membership: %w", err)
	}
	if conflict {
		return created, fmt.Errorf("role conflict: CDC replication role %q must have no members and must not inherit from or grant membership to admin, migrator, or runtime roles", replication.user)
	}
	if err := execFormatted(ctx, adminDB,
		`SELECT format('GRANT CONNECT ON DATABASE %I TO %I', ?::text, ?::text)`,
		admin.database, replication.user,
	); err != nil {
		return created, fmt.Errorf("grant CDC database access: %w", err)
	}
	replDB, closeRepl, err := openBounded(ctx, replication.raw)
	if err != nil {
		return created, fmt.Errorf("connect CDC replication role %q (existing passwords are never rotated automatically; verify CDC_REPLICATION_DSN): %w", replication.user, err)
	}
	defer closeRepl()
	if err := database.Ping(ctx, replDB); err != nil {
		return created, fmt.Errorf("verify CDC replication login: %w", err)
	}
	return created, nil
}

func verifyReplicationPrivileges(ctx context.Context, adminDB *gorm.DB, role string) error {
	var privileges struct {
		CanRead      bool `gorm:"column:can_read"`
		CanInsert    bool `gorm:"column:can_insert"`
		CanUpdate    bool `gorm:"column:can_update"`
		CanDelete    bool `gorm:"column:can_delete"`
		CanUseSchema bool `gorm:"column:can_use_schema"`
	}
	if err := adminDB.WithContext(ctx).Raw(`
		SELECT has_table_privilege(?::text, 'public.outbox_events', 'SELECT') AS can_read,
		       has_table_privilege(?::text, 'public.outbox_events', 'INSERT') AS can_insert,
		       has_table_privilege(?::text, 'public.outbox_events', 'UPDATE') AS can_update,
		       has_table_privilege(?::text, 'public.outbox_events', 'DELETE') AS can_delete,
	       has_schema_privilege(?::text, 'public', 'USAGE') AS can_use_schema
	`, role, role, role, role, role).Scan(&privileges).Error; err != nil {
		return fmt.Errorf("verify CDC replication privileges: %w", err)
	}
	if privileges.CanRead || privileges.CanInsert || privileges.CanUpdate || privileges.CanDelete || privileges.CanUseSchema {
		return fmt.Errorf("role conflict: CDC replication role %q must not have application table or schema privileges", role)
	}
	return nil
}

func ensureRolesAndSchema(
	ctx context.Context,
	adminDB *gorm.DB,
	admin, migrator, runtime parsedEndpoint,
) (createdMig, createdRun bool, err error) {
	var currentDB string
	if err := adminDB.WithContext(ctx).Raw(`SELECT current_database()`).Scan(&currentDB).Error; err != nil {
		return false, false, fmt.Errorf("verify connected database: %w", err)
	}
	if currentDB != admin.database {
		return false, false, fmt.Errorf("connected database %q does not match expected %q", currentDB, admin.database)
	}

	migRole, migExists, err := inspectRole(ctx, adminDB, migrator.user)
	if err != nil {
		return false, false, err
	}
	if migExists {
		if err := validateExistingRole(migRole, "migrator"); err != nil {
			return false, false, err
		}
	}

	runRole, runExists, err := inspectRole(ctx, adminDB, runtime.user)
	if err != nil {
		return false, false, err
	}
	if runExists {
		if err := validateExistingRole(runRole, "runtime"); err != nil {
			return false, false, err
		}
	}

	if migExists && runExists {
		var inherits bool
		if err := adminDB.WithContext(ctx).Raw(
			`SELECT pg_has_role(?, ?, 'MEMBER') OR pg_has_role(?, ?, 'MEMBER')`,
			runtime.user, migrator.user, migrator.user, runtime.user,
		).Scan(&inherits).Error; err != nil {
			return false, false, fmt.Errorf("check role membership overlap: %w", err)
		}
		if inherits {
			return false, false, fmt.Errorf(
				"role conflict: %q and %q must not inherit membership from each other because table ownership bypasses non-forced RLS",
				migrator.user,
				runtime.user,
			)
		}
	}

	// Detect conflicting schema or relation ownership before mutating anything.
	type relOwner struct {
		Name  string `gorm:"column:relname"`
		Kind  string `gorm:"column:relkind"`
		Owner string `gorm:"column:owner"`
	}
	var nonMigratorRels []relOwner
	if err := adminDB.WithContext(ctx).Raw(`
		SELECT c.relname, c.relkind::text AS relkind, pg_get_userbyid(c.relowner) AS owner
		FROM pg_class c
		JOIN pg_namespace n ON n.oid = c.relnamespace
		WHERE n.nspname = 'public'
		  AND c.relkind IN ('r', 'p', 'S', 'v', 'm')
		  AND pg_get_userbyid(c.relowner) <> ?
		ORDER BY c.relname
	`, migrator.user).Scan(&nonMigratorRels).Error; err != nil {
		return false, false, fmt.Errorf("inspect existing public schema objects: %w", err)
	}
	if len(nonMigratorRels) > 0 {
		first := nonMigratorRels[0]
		return false, false, fmt.Errorf(
			"ownership conflict: public.%s is owned by %q instead of migrator role %q (%d object(s) in schema public have conflicting ownership); refusing to overwrite existing local data or reassign existing table ownership automatically",
			first.Name,
			first.Owner,
			migrator.user,
			len(nonMigratorRels),
		)
	}

	type schemaState struct {
		SchemaOwner string `gorm:"column:schema_owner"`
		DBOwner     string `gorm:"column:db_owner"`
	}
	var ss schemaState
	if err := adminDB.WithContext(ctx).Raw(`
		SELECT
			pg_get_userbyid(n.nspowner) AS schema_owner,
			pg_get_userbyid(d.datdba) AS db_owner
		FROM pg_namespace n
		CROSS JOIN pg_database d
		WHERE n.nspname = 'public'
		  AND d.datname = current_database()
	`).Scan(&ss).Error; err != nil {
		return false, false, fmt.Errorf("inspect public schema owner: %w", err)
	}
	if ss.SchemaOwner == "" {
		return false, false, errors.New("schema public does not exist in target database")
	}
	if ss.SchemaOwner != migrator.user &&
		ss.SchemaOwner != admin.user &&
		ss.SchemaOwner != ss.DBOwner &&
		ss.SchemaOwner != "pg_database_owner" {
		return false, false, fmt.Errorf(
			"ownership conflict: schema public is owned by %q (expected %q, database owner %q, or pg_database_owner)",
			ss.SchemaOwner,
			migrator.user,
			ss.DBOwner,
		)
	}

	if !migExists {
		if err := execFormatted(
			ctx,
			adminDB,
			`SELECT format('CREATE ROLE %I LOGIN PASSWORD %L NOSUPERUSER NOCREATEDB NOCREATEROLE NOBYPASSRLS', ?::text, ?::text)`,
			migrator.user,
			migrator.password,
		); err != nil {
			return false, false, fmt.Errorf("create migrator role %q: %w", migrator.user, err)
		}
		createdMig = true
	}

	if !runExists {
		if err := execFormatted(
			ctx,
			adminDB,
			`SELECT format('CREATE ROLE %I LOGIN PASSWORD %L NOSUPERUSER NOCREATEDB NOCREATEROLE NOBYPASSRLS', ?::text, ?::text)`,
			runtime.user,
			runtime.password,
		); err != nil {
			return createdMig, false, fmt.Errorf("create runtime role %q: %w", runtime.user, err)
		}
		createdRun = true
	}

	for _, step := range []struct {
		formatQuery string
		args        []any
	}{
		{
			formatQuery: `SELECT format('GRANT CONNECT, TEMPORARY ON DATABASE %I TO %I', ?::text, ?::text)`,
			args:        []any{admin.database, migrator.user},
		},
		{
			formatQuery: `SELECT format('GRANT CONNECT ON DATABASE %I TO %I', ?::text, ?::text)`,
			args:        []any{admin.database, runtime.user},
		},
		{
			formatQuery: `SELECT 'REVOKE ALL ON SCHEMA public FROM PUBLIC'`,
		},
		{
			formatQuery: `SELECT format('ALTER SCHEMA public OWNER TO %I', ?::text)`,
			args:        []any{migrator.user},
		},
		{
			formatQuery: `SELECT format('GRANT ALL ON SCHEMA public TO %I', ?::text)`,
			args:        []any{migrator.user},
		},
		{
			formatQuery: `SELECT format('GRANT USAGE ON SCHEMA public TO %I', ?::text)`,
			args:        []any{runtime.user},
		},
		{
			formatQuery: `SELECT format('REVOKE CREATE ON SCHEMA public FROM %I', ?::text)`,
			args:        []any{runtime.user},
		},
	} {
		if err := execFormatted(ctx, adminDB, step.formatQuery, step.args...); err != nil {
			return createdMig, createdRun, fmt.Errorf("configure database/schema ownership: %w", err)
		}
	}

	return createdMig, createdRun, nil
}

func configureDefaultPrivileges(ctx context.Context, migDB *gorm.DB, migratorRole, runtimeRole string) error {
	for _, step := range []struct {
		formatQuery string
		args        []any
	}{
		{
			formatQuery: `SELECT format('ALTER DEFAULT PRIVILEGES FOR ROLE %I IN SCHEMA public GRANT SELECT, INSERT, UPDATE, DELETE ON TABLES TO %I', ?::text, ?::text)`,
			args:        []any{migratorRole, runtimeRole},
		},
		{
			formatQuery: `SELECT format('ALTER DEFAULT PRIVILEGES FOR ROLE %I IN SCHEMA public GRANT USAGE, SELECT ON SEQUENCES TO %I', ?::text, ?::text)`,
			args:        []any{migratorRole, runtimeRole},
		},
	} {
		if err := execFormatted(ctx, migDB, step.formatQuery, step.args...); err != nil {
			return fmt.Errorf("configure default privileges: %w", err)
		}
	}
	return nil
}

func reconcileRuntimeGrants(ctx context.Context, migDB *gorm.DB, runtimeRole string) error {
	for _, step := range []struct {
		formatQuery string
		args        []any
	}{
		{
			formatQuery: `SELECT format('GRANT USAGE ON SCHEMA public TO %I', ?::text)`,
			args:        []any{runtimeRole},
		},
		{
			formatQuery: `SELECT format('GRANT SELECT, INSERT, UPDATE, DELETE ON ALL TABLES IN SCHEMA public TO %I', ?::text)`,
			args:        []any{runtimeRole},
		},
		{
			formatQuery: `SELECT format('GRANT USAGE, SELECT ON ALL SEQUENCES IN SCHEMA public TO %I', ?::text)`,
			args:        []any{runtimeRole},
		},
	} {
		if err := execFormatted(ctx, migDB, step.formatQuery, step.args...); err != nil {
			return fmt.Errorf("grant runtime privileges: %w", err)
		}
	}
	if err := execFormatted(
		ctx,
		migDB,
		`SELECT format('REVOKE SELECT, UPDATE, DELETE ON TABLE public.outbox_events FROM %I, PUBLIC', ?::text)`,
		runtimeRole,
	); err != nil {
		return fmt.Errorf("restrict runtime outbox privileges: %w", err)
	}

	for _, tbl := range operationalTables {
		var exists bool
		if err := migDB.WithContext(ctx).Raw(`
			SELECT EXISTS (
				SELECT 1
				FROM pg_class c
				JOIN pg_namespace n ON n.oid = c.relnamespace
				WHERE n.nspname = 'public'
				  AND c.relname = ?
				  AND c.relkind IN ('r', 'p')
			)
		`, tbl).Scan(&exists).Error; err != nil {
			return fmt.Errorf("check operational table %q: %w", tbl, err)
		}
		if !exists {
			continue
		}
		if err := execFormatted(
			ctx,
			migDB,
			`SELECT format('REVOKE ALL ON TABLE public.%I FROM %I, PUBLIC', ?::text, ?::text)`,
			tbl,
			runtimeRole,
		); err != nil {
			return fmt.Errorf("revoke operational table %q: %w", tbl, err)
		}

		var seqNames []string
		if err := migDB.WithContext(ctx).Raw(`
			SELECT s.relname
			FROM pg_class s
			JOIN pg_depend d ON d.objid = s.oid AND d.deptype = 'a'
			JOIN pg_class t ON t.oid = d.refobjid
			JOIN pg_namespace n ON n.oid = t.relnamespace
			WHERE n.nspname = 'public'
			  AND t.relname = ?
			  AND s.relkind = 'S'
		`, tbl).Scan(&seqNames).Error; err != nil {
			return fmt.Errorf("inspect operational sequences for %q: %w", tbl, err)
		}
		for _, seq := range seqNames {
			if err := execFormatted(
				ctx,
				migDB,
				`SELECT format('REVOKE ALL ON SEQUENCE public.%I FROM %I, PUBLIC', ?::text, ?::text)`,
				seq,
				runtimeRole,
			); err != nil {
				return fmt.Errorf("revoke operational sequence %q: %w", seq, err)
			}
		}
	}
	return nil
}

func verifyRuntimePostconditions(ctx context.Context, runDB *gorm.DB) error {
	if err := database.VerifyTenantSchemaReady(ctx, runDB); err != nil {
		return fmt.Errorf("verify runtime readiness: %w", err)
	}
	var outboxPrivileges struct {
		CanInsert bool `gorm:"column:can_insert"`
		CanRead   bool `gorm:"column:can_read"`
		CanUpdate bool `gorm:"column:can_update"`
		CanDelete bool `gorm:"column:can_delete"`
	}
	if err := runDB.WithContext(ctx).Raw(`
		SELECT has_table_privilege(current_user, 'public.outbox_events', 'INSERT') AS can_insert,
		       has_table_privilege(current_user, 'public.outbox_events', 'SELECT') AS can_read,
		       has_table_privilege(current_user, 'public.outbox_events', 'UPDATE') AS can_update,
		       has_table_privilege(current_user, 'public.outbox_events', 'DELETE') AS can_delete
	`).Scan(&outboxPrivileges).Error; err != nil {
		return fmt.Errorf("verify outbox privileges: %w", err)
	}
	if !outboxPrivileges.CanInsert || outboxPrivileges.CanRead || outboxPrivileges.CanUpdate || outboxPrivileges.CanDelete {
		return errors.New("runtime privilege mismatch: outbox_events must allow INSERT only")
	}
	for _, tbl := range operationalTables {
		var hasAccess bool
		if err := runDB.WithContext(ctx).Raw(`
			SELECT
				has_table_privilege(current_user, format('public.%I', ?::text), 'SELECT') OR
				has_table_privilege(current_user, format('public.%I', ?::text), 'INSERT') OR
				has_table_privilege(current_user, format('public.%I', ?::text), 'UPDATE') OR
				has_table_privilege(current_user, format('public.%I', ?::text), 'DELETE')
		`, tbl, tbl, tbl, tbl).Scan(&hasAccess).Error; err != nil {
			return fmt.Errorf("verify operational table isolation on %q: %w", tbl, err)
		}
		if hasAccess {
			return fmt.Errorf("runtime privilege leak: runtime role still has access to operational table public.%s", tbl)
		}
	}
	return nil
}

// execFormatted asks PostgreSQL's built-in format() function to quote %I
// identifiers and %L literals from bound parameters before executing the
// resulting DDL statement, eliminating manual SQL string interpolation.
func execFormatted(ctx context.Context, db *gorm.DB, formatQuery string, args ...any) error {
	var ddl string
	if err := db.WithContext(ctx).Raw(formatQuery, args...).Scan(&ddl).Error; err != nil {
		return err
	}
	if strings.TrimSpace(ddl) == "" {
		return errors.New("formatted DDL statement was empty")
	}
	return db.WithContext(ctx).Exec(ddl).Error
}
