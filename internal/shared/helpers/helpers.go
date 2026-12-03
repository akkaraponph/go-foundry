// Package helpers provides shared service defaults and tenant transaction scope checks.
package helpers

import (
	"crypto/rand"
	"log/slog"
	"time"
)

// WithClock returns the current time.
func WithClock() time.Time { return time.Now() }

// WithIDGenerator returns a random text identifier.
func WithIDGenerator() string { return rand.Text() }

// WithLogger returns the default structured logger.
func WithLogger() *slog.Logger { return slog.Default() }
