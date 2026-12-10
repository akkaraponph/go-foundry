package dto

import (
	"time"

	httputils "go-foundry/internal/adapters/http/utils"
	"go-foundry/internal/modules/todo/domain"
)

type ProjectRequest struct {
	Name        string  `json:"name"`
	Description string  `json:"description"`
	Status      *string `json:"status"`
}

type ProjectResponse struct {
	ID          string               `json:"id"`
	WorkspaceID string               `json:"workspace_id"`
	Name        string               `json:"name"`
	Description string               `json:"description"`
	Status      domain.ProjectStatus `json:"status"`
	CreatedAt   time.Time            `json:"created_at"`
	UpdatedAt   time.Time            `json:"updated_at"`
}

func ProjectFromDomain(project domain.Project) ProjectResponse {
	return ProjectResponse(project)
}

type MilestoneRequest struct {
	Title       string               `json:"title"`
	Description string               `json:"description"`
	DueAt       *string              `json:"due_at"`
	Completed   httputils.StrictBool `json:"completed"`
}

type MilestoneResponse struct {
	ID          string     `json:"id"`
	ProjectID   string     `json:"project_id"`
	WorkspaceID string     `json:"workspace_id"`
	Title       string     `json:"title"`
	Description string     `json:"description"`
	DueAt       *time.Time `json:"due_at"`
	Completed   bool       `json:"completed"`
}

func MilestoneFromDomain(milestone domain.Milestone) MilestoneResponse {
	return MilestoneResponse(milestone)
}
