package argon2id

import (
	"encoding/base64"
	"errors"
	"strings"
	"testing"

	"golang.org/x/crypto/argon2"
)

func TestHashAndVerify(t *testing.T) {
	first, err := Hash("correct horse battery staple")
	if err != nil {
		t.Fatal(err)
	}
	second, err := Hash("correct horse battery staple")
	if err != nil {
		t.Fatal(err)
	}
	if first == second || !strings.HasPrefix(first, "$argon2id$v=19$m=19456,t=2,p=1$") {
		t.Fatalf("hash format or random salt is incorrect")
	}
	for _, tc := range []struct {
		password string
		want     bool
	}{
		{"correct horse battery staple", true},
		{"wrong password", false},
	} {
		got, err := Verify(tc.password, first)
		if err != nil || got != tc.want {
			t.Fatalf("Verify(%q) = %t, %v; want %t", tc.password, got, err, tc.want)
		}
	}
}

func TestVerifyUsesEncodedParameters(t *testing.T) {
	salt := []byte("fixed-test-salt!")
	key := argon2.IDKey([]byte("password"), salt, 1, 8*1024, 2, 32)
	encoded := "$argon2id$v=19$m=8192,t=1,p=2$" +
		base64.RawStdEncoding.EncodeToString(salt) + "$" +
		base64.RawStdEncoding.EncodeToString(key)
	got, err := Verify("password", encoded)
	if err != nil || !got {
		t.Fatalf("Verify with encoded parameters = %t, %v", got, err)
	}
}

func TestVerifyRejectsMalformedOrExpensiveHashes(t *testing.T) {
	salt := base64.RawStdEncoding.EncodeToString([]byte("fixed-test-salt!"))
	key := base64.RawStdEncoding.EncodeToString(make([]byte, 32))
	for _, encoded := range []string{
		"",
		"$argon2i$v=19$m=19456,t=2,p=1$" + salt + "$" + key,
		"$argon2id$v=16$m=19456,t=2,p=1$" + salt + "$" + key,
		"$argon2id$v=19$m=65537,t=2,p=1$" + salt + "$" + key,
		"$argon2id$v=19$m=19456,t=7,p=1$" + salt + "$" + key,
		"$argon2id$v=19$m=19456,t=2,p=5$" + salt + "$" + key,
		"$argon2id$v=19$m=19456,t=2,p=1$?$" + key,
		"$argon2id$v=19$m=19456,t=2,p=1$" + salt + "$?",
		strings.Repeat("x", maxEncodedBytes+1),
	} {
		if matched, err := Verify("password", encoded); matched || !errors.Is(err, ErrInvalidHash) {
			t.Fatalf("Verify malformed hash = %t, %v", matched, err)
		}
	}
}

func TestPasswordLengthLimit(t *testing.T) {
	password := strings.Repeat("x", maxPasswordBytes+1)
	if _, err := Hash(password); !errors.Is(err, ErrPasswordTooLong) {
		t.Fatalf("Hash long password: %v", err)
	}
	if _, err := Verify(password, ""); !errors.Is(err, ErrPasswordTooLong) {
		t.Fatalf("Verify long password: %v", err)
	}
}
