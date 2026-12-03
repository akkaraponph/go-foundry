package eventbus

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"reflect"
	"sync"
	"testing"
)

func testBus() *Bus { return New(slog.New(slog.NewTextHandler(io.Discard, nil))) }

func TestDispatchOrderAndLifecycle(t *testing.T) {
	bus := testBus()
	var calls []string
	firstID, err := bus.Subscribe("user.created.v1", func(context.Context, Event) error {
		calls = append(calls, "first")
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	_, err = bus.Subscribe("user.created.v1", func(context.Context, Event) error {
		calls = append(calls, "second")
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	_, err = bus.Subscribe(AllEvents, func(context.Context, Event) error {
		calls = append(calls, "wildcard")
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	event, err := NewEvent(context.Background(), "user.created.v1", "user-1")
	if err != nil || event.ID == "" || event.OccurredAt.IsZero() {
		t.Fatalf("event=%+v err=%v", event, err)
	}
	if err := bus.Publish(context.Background(), event); err != nil {
		t.Fatal(err)
	}
	if want := []string{"first", "second", "wildcard"}; !reflect.DeepEqual(calls, want) {
		t.Fatalf("calls=%v want=%v", calls, want)
	}
	if !bus.Unsubscribe("user.created.v1", firstID) {
		t.Fatal("unsubscribe failed")
	}
	calls = nil
	if err := bus.Publish(context.Background(), event); err != nil {
		t.Fatal(err)
	}
	if want := []string{"second", "wildcard"}; !reflect.DeepEqual(calls, want) {
		t.Fatalf("calls=%v want=%v", calls, want)
	}
	if err := bus.Close(); err != nil {
		t.Fatal(err)
	}
	if err := bus.Publish(context.Background(), event); !errors.Is(err, ErrClosed) {
		t.Fatalf("publish after close: %v", err)
	}
	if _, err := bus.Subscribe("user.created.v1", func(context.Context, Event) error { return nil }); !errors.Is(err, ErrClosed) {
		t.Fatalf("subscribe after close: %v", err)
	}
}

func TestHandlerFailuresAndCancellation(t *testing.T) {
	bus := testBus()
	broken := errors.New("observer failed")
	var called int
	for _, handler := range []Handler{
		func(context.Context, Event) error { return broken },
		func(context.Context, Event) error { panic("broken observer") },
		func(context.Context, Event) error { called++; return nil },
	} {
		if _, err := bus.Subscribe("user.created.v1", handler); err != nil {
			t.Fatal(err)
		}
	}
	event, err := NewEvent(context.Background(), "user.created.v1", "user-1")
	if err != nil {
		t.Fatal(err)
	}
	if err := bus.Publish(context.Background(), event); err != nil || called != 1 {
		t.Fatalf("best effort publish err=%v called=%d", err, called)
	}
	err = bus.PublishStrict(context.Background(), event)
	if !errors.Is(err, broken) || !errors.Is(err, ErrHandlerPanic) || called != 2 {
		t.Fatalf("strict publish err=%v called=%d", err, called)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := bus.Publish(ctx, event); !errors.Is(err, context.Canceled) || called != 2 {
		t.Fatalf("canceled publish err=%v called=%d", err, called)
	}
}

func TestConcurrentPublishAndSubscribe(t *testing.T) {
	bus := testBus()
	event, err := NewEvent(context.Background(), "user.created.v1", "user-1")
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			id, err := bus.Subscribe(event.Type, func(context.Context, Event) error { return nil })
			if err == nil {
				_ = bus.Publish(context.Background(), event)
				bus.Unsubscribe(event.Type, id)
			}
		}()
	}
	wg.Wait()
}
