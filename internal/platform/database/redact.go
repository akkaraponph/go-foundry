package database

import (
	"net/url"
	"regexp"
	"strings"
)

var (
	uriUserInfoPattern    = regexp.MustCompile(`([a-zA-Z][a-zA-Z0-9+.-]*://)[^/\s@]+@`)
	pgSchemeTokenPattern  = regexp.MustCompile(`(?i)\bpostgres(?:ql)?://[^\s"']+`)
	invalidPortFragmentRe = regexp.MustCompile(`invalid port ":[^"]*"`)
	kvPasswordPattern     = regexp.MustCompile(`(?i)\bpassword\s*=\s*('[^']*'|"[^"]*"|\S+)`)
)

// RedactSecrets scrubs explicit DSNs/secrets, URI userinfo credentials,
// truncated postgres:// tokens (such as unencoded '#' fragments), and
// key-value password parameters from diagnostic messages before output.
func RedactSecrets(msg string, secrets ...string) string {
	out := msg
	for _, s := range secrets {
		trimmed := strings.TrimSpace(s)
		if trimmed == "" {
			continue
		}
		for _, candidate := range []string{
			s,
			trimmed,
			url.QueryEscape(trimmed),
			url.PathEscape(trimmed),
		} {
			if candidate != "" {
				out = strings.ReplaceAll(out, candidate, "[REDACTED]")
			}
		}
		if u, err := url.Parse(trimmed); err == nil && u.User != nil {
			if pass, ok := u.User.Password(); ok && pass != "" {
				out = strings.ReplaceAll(out, pass, "[REDACTED]")
				out = strings.ReplaceAll(out, url.QueryEscape(pass), "[REDACTED]")
			}
		}
	}
	out = uriUserInfoPattern.ReplaceAllString(out, "${1}[REDACTED]@")
	out = pgSchemeTokenPattern.ReplaceAllString(out, "postgres://[REDACTED]")
	out = invalidPortFragmentRe.ReplaceAllString(out, `invalid port ":[REDACTED]"`)
	out = kvPasswordPattern.ReplaceAllString(out, "password=[REDACTED]")
	return out
}
