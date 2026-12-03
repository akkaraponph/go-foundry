package helpers

import (
	"context"
	"strings"
)

type correlationIDKey struct{}

// WithCorrelationID attaches a trimmed request correlation identifier to ctx.
func WithCorrelationID(ctx context.Context, id string) context.Context {
	trimmed := strings.TrimSpace(id)
	if trimmed == "" {
		return ctx
	}
	return context.WithValue(ctx, correlationIDKey{}, trimmed)
}

// CorrelationID returns the correlation identifier stored in ctx, or "".
func CorrelationID(ctx context.Context) string {
	if ctx == nil {
		return ""
	}
	id, _ := ctx.Value(correlationIDKey{}).(string)
	return id
}
