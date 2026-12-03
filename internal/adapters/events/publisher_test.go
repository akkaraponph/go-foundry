package eventsadapter

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"testing"

	"golang-hexagonal-base/internal/modules/core/domain/events"
	"golang-hexagonal-base/internal/platform/eventbus"
)

func TestPublisherEmitsMinimalUserCreatedFact(t *testing.T) {
	bus := eventbus.New(slog.New(slog.NewTextHandler(io.Discard, nil)))
	var seen []eventbus.Event
	if _, err := bus.Subscribe(events.UserCreatedType, func(_ context.Context, event eventbus.Event) error {
		seen = append(seen, event)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if err := (Publisher{Bus: bus}).PublishUserCreated(context.Background(), "user-1"); err != nil {
		t.Fatal(err)
	}
	if len(seen) != 1 {
		t.Fatalf("received %d events, want 1", len(seen))
	}
	fact, ok := seen[0].Payload.(events.UserCreated)
	if !ok || fact.UserID != "user-1" || seen[0].ID == "" || seen[0].Type != events.UserCreatedType {
		t.Fatalf("unexpected event: %+v", seen[0])
	}
	if err := bus.Close(); err != nil {
		t.Fatal(err)
	}
	if err := (Publisher{Bus: bus}).PublishUserCreated(context.Background(), "user-2"); !errors.Is(err, eventbus.ErrClosed) {
		t.Fatalf("publish after close = %v, want ErrClosed", err)
	}
}
