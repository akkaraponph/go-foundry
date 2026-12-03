package events

const UserCreatedType = "user.created.v1"

// UserCreated contains only the fact other modules need to observe.
type UserCreated struct {
	UserID string
}
