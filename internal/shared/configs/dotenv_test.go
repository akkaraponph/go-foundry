package configs

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeFile(t *testing.T, path, contents string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(contents), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestParseDotEnv(t *testing.T) {
	path := filepath.Join(t.TempDir(), ".env")
	writeFile(t, path, `
# comment
PLAIN=value
export EXPORTED=yes
SPACED = padded value  # trailing comment
HASH=a#b
EMPTY=
SINGLE='literal \n # kept'
DOUBLE="line\nnext \"quoted\" # kept" # comment
URL=http://localhost:3100/path?x=1
`)
	file, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	got, err := parseDotEnv(file)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{
		"PLAIN":    "value",
		"EXPORTED": "yes",
		"SPACED":   "padded value",
		"HASH":     "a#b",
		"EMPTY":    "",
		"SINGLE":   `literal \n # kept`,
		"DOUBLE":   "line\nnext \"quoted\" # kept",
		"URL":      "http://localhost:3100/path?x=1",
	}
	if len(got) != len(want) {
		t.Fatalf("got %d keys: %q", len(got), got)
	}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("%s = %q, want %q", k, got[k], v)
		}
	}
}

func TestParseDotEnvRejectsMalformedLinesWithoutLeakingValues(t *testing.T) {
	for _, contents := range []string{
		"NO_EQUALS\n",
		"1BAD=x\n",
		"BAD KEY=x\n",
		"OPEN=\"s3cret\n",
		"TRAIL='s3cret' extra\n",
	} {
		path := filepath.Join(t.TempDir(), ".env")
		writeFile(t, path, contents)
		err := loadDotEnv(path, true)
		if err == nil {
			t.Fatalf("accepted %q", contents)
		}
		if strings.Contains(err.Error(), "s3cret") || !strings.Contains(err.Error(), "line 1") {
			t.Fatalf("error for %q = %v", contents, err)
		}
	}
}

func TestLoadReadsDotEnvWithoutOverridingEnvironment(t *testing.T) {
	t.Chdir(t.TempDir())
	setRequiredEnv(t)
	t.Setenv("APP_CONFIG_FILE", "")
	t.Setenv("APP_ENV_FILE", "")
	t.Setenv("HTTP_ADDR", "")
	t.Setenv("APP_LOG_LEVEL", "")
	os.Unsetenv("APP_LOG_LEVEL") // t.Setenv restores it after the test
	t.Setenv("APP_HTTP_ADDR", ":7000")

	writeFile(t, ".env", "APP_HTTP_ADDR=:8000\nAPP_LOG_LEVEL=debug\n")
	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.HTTP.Addr != ":7000" {
		t.Fatalf("shell variable was overridden: %q", cfg.HTTP.Addr)
	}
	if cfg.Log.Level != "debug" {
		t.Fatalf(".env value not applied: %q", cfg.Log.Level)
	}
}

func TestLoadUsesExplicitEnvFile(t *testing.T) {
	t.Chdir(t.TempDir())
	setRequiredEnv(t)
	t.Setenv("APP_CONFIG_FILE", "")
	t.Setenv("HTTP_ADDR", "")
	t.Setenv("APP_HTTP_ADDR", "")
	os.Unsetenv("APP_HTTP_ADDR")

	custom := filepath.Join(t.TempDir(), "local.env")
	writeFile(t, custom, "APP_HTTP_ADDR=:9100\n")
	t.Setenv("APP_ENV_FILE", custom)
	cfg, err := Load()
	if err != nil || cfg.HTTP.Addr != ":9100" {
		t.Fatalf("explicit env file: %+v, %v", cfg.HTTP, err)
	}

	t.Setenv("APP_ENV_FILE", filepath.Join(t.TempDir(), "missing.env"))
	if _, err := Load(); err == nil || !strings.Contains(err.Error(), "open env file") {
		t.Fatalf("missing explicit env file: %v", err)
	}
}
