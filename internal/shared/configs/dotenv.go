package configs

import (
	"bufio"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"regexp"
	"strings"
)

var envKey = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// LoadProcessDotEnv loads an optional .env file in the working directory
// (or the required file named in APP_ENV_FILE) into the process environment
// without overriding variables that are already set.
func LoadProcessDotEnv() error {
	envFile, required := os.LookupEnv("APP_ENV_FILE")
	if !required || envFile == "" {
		envFile, required = ".env", false
	}
	return loadDotEnv(envFile, required)
}

// loadDotEnv sets variables from a dotenv file that are not already present
// in the process environment, so real environment variables always win.
// A missing file is ignored unless required is true.
func loadDotEnv(path string, required bool) error {
	file, err := os.Open(path)
	if err != nil {
		if !required && errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		return fmt.Errorf("open env file: %w", err)
	}
	defer file.Close()

	values, err := parseDotEnv(file)
	if err != nil {
		return fmt.Errorf("parse env file %s: %w", path, err)
	}
	for key, value := range values {
		if _, set := os.LookupEnv(key); set {
			continue
		}
		if err := os.Setenv(key, value); err != nil {
			return fmt.Errorf("set %s from env file: %w", key, err)
		}
	}
	return nil
}

// parseDotEnv reads KEY=VALUE lines. It supports blank lines, # comments,
// an optional "export " prefix, single quotes (literal), double quotes (with
// \n, \t, \", and \\ escapes), and trailing " # comment" on unquoted values.
// Errors name the line but never include values, which may be secrets.
func parseDotEnv(file *os.File) (map[string]string, error) {
	values := map[string]string{}
	scanner := bufio.NewScanner(file)
	for n := 1; scanner.Scan(); n++ {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		line = strings.TrimPrefix(line, "export ")
		key, raw, ok := strings.Cut(line, "=")
		key = strings.TrimSpace(key)
		if !ok || !envKey.MatchString(key) {
			return nil, fmt.Errorf("line %d: expected KEY=VALUE", n)
		}
		value, err := parseDotEnvValue(strings.TrimSpace(raw))
		if err != nil {
			return nil, fmt.Errorf("line %d (%s): %w", n, key, err)
		}
		values[key] = value
	}
	if err := scanner.Err(); err != nil {
		return nil, err
	}
	return values, nil
}

func parseDotEnvValue(raw string) (string, error) {
	if raw == "" {
		return "", nil
	}
	switch quote := raw[0]; quote {
	case '\'', '"':
		end := closingQuote(raw, quote)
		if end < 0 {
			return "", errors.New("unterminated quoted value")
		}
		if rest := strings.TrimSpace(raw[end+1:]); rest != "" && !strings.HasPrefix(rest, "#") {
			return "", errors.New("unexpected text after quoted value")
		}
		inner := raw[1:end]
		if quote == '\'' {
			return inner, nil
		}
		return strings.NewReplacer(`\n`, "\n", `\t`, "\t", `\"`, `"`, `\\`, `\`).Replace(inner), nil
	default:
		if i := strings.Index(raw, " #"); i >= 0 {
			raw = raw[:i]
		}
		return strings.TrimSpace(raw), nil
	}
}

// closingQuote returns the index of the quote that closes raw[0], skipping
// backslash-escaped quotes inside double-quoted values.
func closingQuote(raw string, quote byte) int {
	for i := 1; i < len(raw); i++ {
		if quote == '"' && raw[i] == '\\' {
			i++
			continue
		}
		if raw[i] == quote {
			return i
		}
	}
	return -1
}
