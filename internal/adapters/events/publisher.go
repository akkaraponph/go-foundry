package eventsadapter

import (
	"context"
	"errors"
	"log/slog"

	"golang-hexagonal-base/internal/modules/core/domain/events"
	"golang-hexagonal-base/internal/platform/eventbus"
)

type Publisher struct{ Bus *eventbus.Bus }

func (p Publisher) PublishUserCreated(ctx context.Context, userID string) error {
	event, err := eventbus.NewEvent(ctx, events.UserCreatedType, events.UserCreated{UserID: userID})
	if err != nil {
		return err
	}
	return p.Bus.Publish(ctx, event)
}

// LogUserCreated observes a successful user creation without changing state.
func LogUserCreated(logger *slog.Logger) eventbus.Handler {
	return func(ctx context.Context, event eventbus.Event) error {
		fact, ok := event.Payload.(events.UserCreated)
		if !ok {
			return errors.New("invalid user.created payload")
		}
		logger.InfoContext(ctx, "user created", "event_id", event.ID, "user_id", fact.UserID)
		return nil
	}
}
