// Package argon2id hashes passwords with Argon2id and verifies PHC encoded hashes.
package argon2id

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"golang.org/x/crypto/argon2"
)

const (
	memoryKiB   = 19 * 1024
	iterations  = 2
	parallelism = 1
	saltLength  = 16
	keyLength   = 32

	maxPasswordBytes = 1 << 20
	maxEncodedBytes  = 512
	maxMemoryKiB     = 64 * 1024
	maxIterations    = 6
	maxParallelism   = 4
)

var (
	ErrInvalidHash     = errors.New("invalid argon2id hash")
	ErrPasswordTooLong = errors.New("password exceeds 1 MiB")
)

// Hash creates a PHC encoded Argon2id hash with a fresh random salt.
func Hash(password string) (string, error) {
	if len(password) > maxPasswordBytes {
		return "", ErrPasswordTooLong
	}
	salt := make([]byte, saltLength)
	if _, err := rand.Read(salt); err != nil {
		return "", fmt.Errorf("generate password salt: %w", err)
	}
	key := argon2.IDKey([]byte(password), salt, iterations, memoryKiB, parallelism, keyLength)
	return fmt.Sprintf("$argon2id$v=%d$m=%d,t=%d,p=%d$%s$%s",
		argon2.Version, memoryKiB, iterations, parallelism,
		base64.RawStdEncoding.EncodeToString(salt),
		base64.RawStdEncoding.EncodeToString(key)), nil
}

// Verify reports whether password matches an encoded hash. A malformed hash
// returns ErrInvalidHash; a valid hash with a wrong password returns false, nil.
func Verify(password, encoded string) (bool, error) {
	if len(password) > maxPasswordBytes {
		return false, ErrPasswordTooLong
	}
	params, salt, expected, err := parse(encoded)
	if err != nil {
		return false, err
	}
	actual := argon2.IDKey([]byte(password), salt, params.iterations, params.memoryKiB, params.parallelism, uint32(len(expected)))
	return subtle.ConstantTimeCompare(actual, expected) == 1, nil
}

type parameters struct {
	memoryKiB   uint32
	iterations  uint32
	parallelism uint8
}

func parse(encoded string) (parameters, []byte, []byte, error) {
	if len(encoded) > maxEncodedBytes {
		return parameters{}, nil, nil, ErrInvalidHash
	}
	parts := strings.Split(encoded, "$")
	if len(parts) != 6 || parts[0] != "" || parts[1] != "argon2id" || parts[2] != "v=19" {
		return parameters{}, nil, nil, ErrInvalidHash
	}
	costs := strings.Split(parts[3], ",")
	if len(costs) != 3 || !strings.HasPrefix(costs[0], "m=") ||
		!strings.HasPrefix(costs[1], "t=") || !strings.HasPrefix(costs[2], "p=") {
		return parameters{}, nil, nil, ErrInvalidHash
	}
	memory, errM := strconv.ParseUint(strings.TrimPrefix(costs[0], "m="), 10, 32)
	time, errT := strconv.ParseUint(strings.TrimPrefix(costs[1], "t="), 10, 32)
	threads, errP := strconv.ParseUint(strings.TrimPrefix(costs[2], "p="), 10, 8)
	if errM != nil || errT != nil || errP != nil || time == 0 || time > maxIterations ||
		threads == 0 || threads > maxParallelism || memory < 8*threads || memory > maxMemoryKiB {
		return parameters{}, nil, nil, ErrInvalidHash
	}
	salt, err := base64.RawStdEncoding.Strict().DecodeString(parts[4])
	if err != nil || len(salt) < saltLength || len(salt) > 32 {
		return parameters{}, nil, nil, ErrInvalidHash
	}
	key, err := base64.RawStdEncoding.Strict().DecodeString(parts[5])
	if err != nil || len(key) < 16 || len(key) > 64 {
		return parameters{}, nil, nil, ErrInvalidHash
	}
	return parameters{uint32(memory), uint32(time), uint8(threads)}, salt, key, nil
}
