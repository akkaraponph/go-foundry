package ports

import (
	"context"
	"time"

	core "go-foundry/internal/modules/core/ports"
)

type Activity struct {
	ID, TodoID, ActorID, Kind, Body string
	NextID                          *string
	CreatedAt                       time.Time
}

type ActivityPage struct {
	Items []Activity
	Count int
}

type ActivityService interface {
	Comment(context.Context, core.UserID, core.TenantID, string, string) (Activity, error)
	ListActivity(context.Context, core.UserID, core.TenantID, string, int, int) (ActivityPage, error)
}
