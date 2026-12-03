package localbootstrap_test

import (
	"strings"
	"testing"

	"go-foundry/internal/platform/database/localbootstrap"
)

func TestValidateConfigRejectsUnsafeInputsWithoutLeakingSecrets(t *testing.T) {
	const (
		adminPass = "AdminSecret_12345"
		migPass   = "MigratorSecret_12345"
		runPass   = "RuntimeSecret_12345"
		fragPass  = "FragmentLeakPrefix#9999"
	)

	validAdmin := "postgres://hexagonal:" + adminPass + "@127.0.0.1:5432/hexagonal?sslmode=disable"
	validMig := "postgres://app_migrator:" + migPass + "@127.0.0.1:5432/hexagonal?sslmode=disable"
	validRun := "postgres://app_runtime:" + runPass + "@127.0.0.1:5432/hexagonal?sslmode=disable"

	cases := []struct {
		name    string
		cfg     localbootstrap.Config
		wantSub string
	}{
		{
			name: "missing admin DSN",
			cfg: localbootstrap.Config{
				MigratorDSN: validMig,
				RuntimeDSN:  validRun,
			},
			wantSub: "LOCAL_DB_ADMIN_DSN",
		},
		{
			name: "unencoded hash in URI password redacted on parse error",
			cfg: localbootstrap.Config{
				AdminDSN:    "postgres://hexagonal:" + fragPass + "@127.0.0.1:5432/hexagonal?sslmode=disable",
				MigratorDSN: validMig,
				RuntimeDSN:  validRun,
			},
			wantSub: "parse LOCAL_DB_ADMIN_DSN",
		},
		{
			name: "non-local host rejected",
			cfg: localbootstrap.Config{
				AdminDSN:    "postgres://hexagonal:" + adminPass + "@db.example.internal:5432/hexagonal?sslmode=disable",
				MigratorDSN: "postgres://app_migrator:" + migPass + "@db.example.internal:5432/hexagonal?sslmode=disable",
				RuntimeDSN:  "postgres://app_runtime:" + runPass + "@db.example.internal:5432/hexagonal?sslmode=disable",
			},
			wantSub: "local development only",
		},
		{
			name: "placeholder password rejected",
			cfg: localbootstrap.Config{
				AdminDSN:    validAdmin,
				MigratorDSN: validMig,
				RuntimeDSN:  "postgres://app_runtime:CHANGE_ME@127.0.0.1:5432/hexagonal?sslmode=disable",
			},
			wantSub: "password",
		},
		{
			name: "identical migrator and runtime roles rejected",
			cfg: localbootstrap.Config{
				AdminDSN:    validAdmin,
				MigratorDSN: validMig,
				RuntimeDSN:  "postgres://app_migrator:" + runPass + "@127.0.0.1:5432/hexagonal?sslmode=disable",
			},
			wantSub: "distinct",
		},
		{
			name: "mismatched database target rejected",
			cfg: localbootstrap.Config{
				AdminDSN:    validAdmin,
				MigratorDSN: "postgres://app_migrator:" + migPass + "@127.0.0.1:5432/other_db?sslmode=disable",
				RuntimeDSN:  validRun,
			},
			wantSub: "same database",
		},
		{
			name: "sql injection role identifier rejected",
			cfg: localbootstrap.Config{
				AdminDSN:    validAdmin,
				MigratorDSN: "postgres://bad-role-name:" + migPass + "@127.0.0.1:5432/hexagonal?sslmode=disable",
				RuntimeDSN:  validRun,
			},
			wantSub: "identifier",
		},
		{
			name: "replication role cannot reuse runtime identity",
			cfg: localbootstrap.Config{
				AdminDSN: validAdmin, MigratorDSN: validMig, RuntimeDSN: validRun,
				ReplicationDSN: "postgres://app_runtime:" + runPass + "@127.0.0.1:5432/hexagonal?sslmode=disable",
			},
			wantSub: "distinct",
		},
		{
			name: "replication DSN must target same database",
			cfg: localbootstrap.Config{
				AdminDSN: validAdmin, MigratorDSN: validMig, RuntimeDSN: validRun,
				ReplicationDSN: "postgres://cdc_role:CdcPass_12345@127.0.0.1:5432/other_db?sslmode=disable",
			},
			wantSub: "same local PostgreSQL server and database",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := localbootstrap.Validate(tc.cfg)
			if err == nil {
				t.Fatal("Validate succeeded, want error")
			}
			msg := err.Error()
			if !strings.Contains(msg, tc.wantSub) {
				t.Fatalf("Validate error = %q, want substring %q", msg, tc.wantSub)
			}
			for _, secret := range []string{adminPass, migPass, runPass, fragPass, "FragmentLeakPrefix"} {
				if strings.Contains(msg, secret) {
					t.Fatalf("Validate error leaked secret %q in %q", secret, msg)
				}
			}
		})
	}
}
