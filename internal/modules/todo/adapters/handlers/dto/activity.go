package dto

import (
	"time"

	"go-foundry/internal/modules/todo/ports"
)

type Comment struct {
	Body string `json:"body"`
}

type Activity struct {
	ID        string    `json:"id"`
	TodoID    string    `json:"todo_id"`
	ActorID   string    `json:"actor_id"`
	Kind      string    `json:"kind"`
	Body      string    `json:"body,omitempty"`
	NextID    *string   `json:"next_id,omitempty"`
	CreatedAt time.Time `json:"created_at"`
}

func ActivityFrom(a ports.Activity) Activity {
	return Activity{a.ID, a.TodoID, a.ActorID, a.Kind, a.Body, a.NextID, a.CreatedAt}
}
