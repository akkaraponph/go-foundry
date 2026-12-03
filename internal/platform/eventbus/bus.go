// Package eventbus dispatches best-effort internal events within one process.
package eventbus

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"
)

const AllEvents = "*"

var (
	ErrClosed       = errors.New("event bus closed")
	ErrInvalidEvent = errors.New("invalid event")
	ErrHandlerPanic = errors.New("event handler panicked")
)

type Event struct {
	ID         string
	Type       string
	OccurredAt time.Time
	Payload    any // Handlers must treat the payload as read-only.
}

func NewEvent(ctx context.Context, eventType string, payload any) (Event, error) {
	if err := ctx.Err(); err != nil {
		return Event{}, err
	}
	if eventType == "" || eventType == AllEvents || payload == nil {
		return Event{}, ErrInvalidEvent
	}
	var id [16]byte
	if _, err := rand.Read(id[:]); err != nil {
		return Event{}, fmt.Errorf("generate event id: %w", err)
	}
	return Event{ID: hex.EncodeToString(id[:]), Type: eventType, OccurredAt: time.Now().UTC(), Payload: payload}, nil
}

type Handler func(context.Context, Event) error

type subscription struct {
	id      uint64
	handler Handler
}

// Bus dispatches a snapshot of handlers synchronously, in subscription order.
// Close rejects future work but does not wait for a dispatch already in progress.
type Bus struct {
	mu       sync.RWMutex
	nextID   uint64
	handlers map[string][]subscription
	closed   bool
	logger   *slog.Logger
}

func New(logger *slog.Logger) *Bus {
	if logger == nil {
		logger = slog.Default()
	}
	return &Bus{handlers: make(map[string][]subscription), logger: logger}
}

func (b *Bus) Subscribe(eventType string, handler Handler) (uint64, error) {
	if eventType == "" || handler == nil {
		return 0, ErrInvalidEvent
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.closed {
		return 0, ErrClosed
	}
	b.nextID++
	id := b.nextID
	b.handlers[eventType] = append(b.handlers[eventType], subscription{id: id, handler: handler})
	return id, nil
}

func (b *Bus) Unsubscribe(eventType string, id uint64) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	for i, sub := range b.handlers[eventType] {
		if sub.id == id {
			b.handlers[eventType] = append(b.handlers[eventType][:i], b.handlers[eventType][i+1:]...)
			return true
		}
	}
	return false
}

func (b *Bus) Publish(ctx context.Context, event Event) error {
	return b.dispatch(ctx, event, false)
}

// PublishStrict returns joined handler errors after continuing the dispatch.
func (b *Bus) PublishStrict(ctx context.Context, event Event) error {
	return b.dispatch(ctx, event, true)
}

func (b *Bus) dispatch(ctx context.Context, event Event, strict bool) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if event.ID == "" || event.Type == "" || event.Type == AllEvents || event.OccurredAt.IsZero() || event.Payload == nil {
		return ErrInvalidEvent
	}
	b.mu.RLock()
	if b.closed {
		b.mu.RUnlock()
		return ErrClosed
	}
	handlers := append([]subscription(nil), b.handlers[event.Type]...)
	handlers = append(handlers, b.handlers[AllEvents]...)
	b.mu.RUnlock()

	var failures []error
	for _, sub := range handlers {
		if err := invoke(ctx, sub.handler, event); err != nil {
			b.logger.ErrorContext(ctx, "event handler failed", "event_type", event.Type, "event_id", event.ID, "error", err)
			if strict {
				failures = append(failures, err)
			}
		}
	}
	return errors.Join(failures...)
}

func invoke(ctx context.Context, handler Handler, event Event) (err error) {
	defer func() {
		if recovered := recover(); recovered != nil {
			err = fmt.Errorf("%w: %v", ErrHandlerPanic, recovered)
		}
	}()
	return handler(ctx, event)
}

func (b *Bus) Close() error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.closed = true
	b.handlers = nil
	return nil
}
