package jwt

import (
	"errors"
	"strings"
	"testing"
	"time"

	gojwt "github.com/golang-jwt/jwt/v5"
)

func TestIssueAndVerify(t *testing.T) {
	secret := []byte(strings.Repeat("s", 32))
	manager, err := New(secret, "example", "example-api", 15*time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	token, err := manager.Issue("user-123")
	if err != nil {
		t.Fatal(err)
	}
	secret[0] = 'x' // New must retain its own copy.
	subject, err := manager.Verify(token)
	if err != nil || subject != "user-123" {
		t.Fatalf("Verify = %q, %v", subject, err)
	}
	if _, err := manager.Issue(" "); !errors.Is(err, ErrInvalidSubject) {
		t.Fatalf("Issue blank subject: %v", err)
	}
	if _, err := manager.Issue(" user "); !errors.Is(err, ErrInvalidSubject) {
		t.Fatalf("Issue padded subject: %v", err)
	}
}

func TestNewRejectsInvalidSettings(t *testing.T) {
	key := []byte(strings.Repeat("k", 32))
	for _, tc := range []struct {
		secret   []byte
		issuer   string
		audience string
		ttl      time.Duration
	}{
		{key[:31], "issuer", "audience", time.Minute},
		{key, "", "audience", time.Minute},
		{key, " issuer ", "audience", time.Minute},
		{key, "issuer", "", time.Minute},
		{key, "issuer", "audience", 0},
		{key, "issuer", "audience", 31 * 24 * time.Hour},
	} {
		if _, err := New(tc.secret, tc.issuer, tc.audience, tc.ttl); !errors.Is(err, ErrInvalidConfig) {
			t.Fatalf("New(%q, %q, %v): %v", tc.issuer, tc.audience, tc.ttl, err)
		}
	}
}

func TestVerifyRejectsInvalidTokens(t *testing.T) {
	secret := []byte(strings.Repeat("s", 32))
	manager, err := New(secret, "example", "example-api", time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	valid := gojwt.RegisteredClaims{
		Issuer:    "example",
		Audience:  gojwt.ClaimStrings{"example-api"},
		Subject:   "user-123",
		IssuedAt:  gojwt.NewNumericDate(now),
		NotBefore: gojwt.NewNumericDate(now),
		ExpiresAt: gojwt.NewNumericDate(now.Add(time.Minute)),
	}
	sign := func(method gojwt.SigningMethod, claims gojwt.RegisteredClaims, key any) string {
		t.Helper()
		token, err := gojwt.NewWithClaims(method, claims).SignedString(key)
		if err != nil {
			t.Fatal(err)
		}
		return token
	}
	wrongIssuer := valid
	wrongIssuer.Issuer = "other"
	wrongAudience := valid
	wrongAudience.Audience = gojwt.ClaimStrings{"other"}
	expired := valid
	expired.ExpiresAt = gojwt.NewNumericDate(now.Add(-time.Minute))
	missingExpiry := valid
	missingExpiry.ExpiresAt = nil
	missingIssuedAt := valid
	missingIssuedAt.IssuedAt = nil
	missingNotBefore := valid
	missingNotBefore.NotBefore = nil
	missingSubject := valid
	missingSubject.Subject = ""
	for _, encoded := range []string{
		"",
		"not-a-token",
		strings.Repeat("x", maxTokenBytes+1),
		sign(gojwt.SigningMethodHS256, valid, []byte(strings.Repeat("x", 32))),
		sign(gojwt.SigningMethodNone, valid, gojwt.UnsafeAllowNoneSignatureType),
		sign(gojwt.SigningMethodHS512, valid, secret),
		sign(gojwt.SigningMethodHS256, wrongIssuer, secret),
		sign(gojwt.SigningMethodHS256, wrongAudience, secret),
		sign(gojwt.SigningMethodHS256, expired, secret),
		sign(gojwt.SigningMethodHS256, missingExpiry, secret),
		sign(gojwt.SigningMethodHS256, missingIssuedAt, secret),
		sign(gojwt.SigningMethodHS256, missingNotBefore, secret),
		sign(gojwt.SigningMethodHS256, missingSubject, secret),
	} {
		if subject, err := manager.Verify(encoded); subject != "" || !errors.Is(err, ErrInvalidToken) {
			t.Fatalf("Verify invalid token = %q, %v", subject, err)
		}
	}
}
