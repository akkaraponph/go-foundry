package dto

import (
	"time"

	"go-foundry/internal/modules/todo/domain"
)

type LabelRequest struct {
	Name string `json:"name"`
}

type LabelResponse struct {
	ID          string    `json:"id"`
	WorkspaceID string    `json:"workspace_id"`
	Name        string    `json:"name"`
	CreatedAt   time.Time `json:"created_at"`
}

func LabelFromDomain(label domain.Label) LabelResponse {
	return LabelResponse(label)
}
