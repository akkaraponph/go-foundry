// Package serviceopt holds the functional options shared by application
// services: an injectable clock, ID generator, and logger.
//
// A service stores the resolved Deps and accepts ...Option in its constructor,
// so tests can make time and IDs deterministic without each service redefining
// the same options. It depends only on the standard library.
package serviceopt

import (
	"crypto/rand"
	"log/slog"
	"time"
)

// Deps are the injectable collaborators a service reads at run time.
type Deps struct {
	Now    func() time.Time
	NewID  func() string
	Logger *slog.Logger
}

// Option customizes Deps. A nil Option or a nil value is ignored.
type Option func(*Deps)

// Defaults returns the production collaborators: time.Now, a random text ID,
// and slog.Default.
func Defaults() Deps {
	return Deps{Now: time.Now, NewID: rand.Text, Logger: slog.Default()}
}

// Apply returns Defaults with opts applied in order.
func Apply(opts ...Option) Deps {
	d := Defaults()
	for _, opt := range opts {
		if opt != nil {
			opt(&d)
		}
	}
	return d
}

// WithClock overrides the clock used for new records.
func WithClock(now func() time.Time) Option {
	return func(d *Deps) {
		if now != nil {
			d.Now = now
		}
	}
}

// WithIDGenerator overrides ID generation.
func WithIDGenerator(newID func() string) Option {
	return func(d *Deps) {
		if newID != nil {
			d.NewID = newID
		}
	}
}

// WithLogger overrides the structured logger.
func WithLogger(logger *slog.Logger) Option {
	return func(d *Deps) {
		if logger != nil {
			d.Logger = logger
		}
	}
}
