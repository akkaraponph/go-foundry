package events

import "time"

// UserCreatedOutbox is the durable representation of user.created.v1. Its
// payload intentionally contains only the user ID.
type UserCreatedOutbox struct {
	EventID    string
	UserID     string
	OccurredAt time.Time
}
