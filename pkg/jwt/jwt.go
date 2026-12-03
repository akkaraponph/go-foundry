// Package jwt issues and validates signed tokens for application authentication.
package jwt

import (
	"errors"
	"fmt"
	"strings"
	"time"

	gojwt "github.com/golang-jwt/jwt/v5"
)

const (
	minSecretBytes = 32
	maxTokenBytes  = 4096
	maxTTL         = 30 * 24 * time.Hour
)

var (
	ErrInvalidConfig  = errors.New("invalid JWT configuration")
	ErrInvalidSubject = errors.New("invalid JWT subject")
	ErrInvalidToken   = errors.New("invalid JWT token")
)

// Manager holds the signing policy for one issuer and audience.
type Manager struct {
	secret   []byte
	issuer   string
	audience string
	ttl      time.Duration
}

// New creates a manager using an application supplied secret. The secret must
// contain at least 32 bytes of cryptographically random data.
func New(secret []byte, issuer, audience string, ttl time.Duration) (*Manager, error) {
	if len(secret) < minSecretBytes {
		return nil, fmt.Errorf("%w: secret must contain at least 32 bytes", ErrInvalidConfig)
	}
	if issuer == "" || strings.TrimSpace(issuer) != issuer ||
		audience == "" || strings.TrimSpace(audience) != audience {
		return nil, fmt.Errorf("%w: issuer and audience are required", ErrInvalidConfig)
	}
	if ttl < time.Second || ttl > maxTTL {
		return nil, fmt.Errorf("%w: lifetime must be between 1 second and 30 days", ErrInvalidConfig)
	}
	return &Manager{
		secret:   append([]byte(nil), secret...),
		issuer:   issuer,
		audience: audience,
		ttl:      ttl,
	}, nil
}

// Issue signs a token for subject with a bounded lifetime.
func (m *Manager) Issue(subject string) (string, error) {
	if subject == "" || strings.TrimSpace(subject) != subject {
		return "", ErrInvalidSubject
	}
	now := time.Now().UTC()
	claims := gojwt.RegisteredClaims{
		Issuer:    m.issuer,
		Audience:  gojwt.ClaimStrings{m.audience},
		Subject:   subject,
		IssuedAt:  gojwt.NewNumericDate(now),
		NotBefore: gojwt.NewNumericDate(now),
		ExpiresAt: gojwt.NewNumericDate(now.Add(m.ttl)),
	}
	return gojwt.NewWithClaims(gojwt.SigningMethodHS256, claims).SignedString(m.secret)
}

// Verify validates the signature, algorithm, issuer, audience, and time claims,
// then returns the subject. All rejected tokens return ErrInvalidToken.
func (m *Manager) Verify(encoded string) (string, error) {
	if encoded == "" || len(encoded) > maxTokenBytes {
		return "", ErrInvalidToken
	}
	claims := &gojwt.RegisteredClaims{}
	token, err := gojwt.ParseWithClaims(encoded, claims, func(*gojwt.Token) (any, error) {
		return m.secret, nil
	},
		gojwt.WithValidMethods([]string{gojwt.SigningMethodHS256.Alg()}),
		gojwt.WithIssuer(m.issuer),
		gojwt.WithAudience(m.audience),
		gojwt.WithExpirationRequired(),
		gojwt.WithNotBeforeRequired(),
		gojwt.WithIssuedAt(),
		gojwt.WithStrictDecoding(),
	)
	if err != nil || token == nil || !token.Valid || claims.Subject == "" ||
		strings.TrimSpace(claims.Subject) != claims.Subject ||
		claims.IssuedAt == nil || claims.NotBefore == nil {
		return "", ErrInvalidToken
	}
	return claims.Subject, nil
}
