package ports

import (
	"context"

	coreports "go-foundry/internal/modules/core/ports"
	"go-foundry/internal/modules/todo/domain"

	"github.com/samber/mo"
)

type ProjectInput = domain.ProjectDetails
type MilestoneInput = domain.MilestoneDetails

type ProjectPage struct {
	Items []domain.Project
	Count int
}

type MilestonePage struct {
	Items []domain.Milestone
	Count int
}

// TenantProjectService manages workspace projects and their milestones.
type TenantProjectService interface {
	CreateProject(ctx context.Context, actor coreports.UserID, tenantID coreports.TenantID, input ProjectInput) mo.Result[domain.Project]
	GetProject(ctx context.Context, actor coreports.UserID, tenantID coreports.TenantID, projectID string) mo.Result[domain.Project]
	ListProjects(ctx context.Context, actor coreports.UserID, tenantID coreports.TenantID, page, pageSize int) mo.Result[ProjectPage]
	UpdateProject(ctx context.Context, actor coreports.UserID, tenantID coreports.TenantID, projectID string, input ProjectInput) mo.Result[domain.Project]
	DeleteProject(ctx context.Context, actor coreports.UserID, tenantID coreports.TenantID, projectID string) mo.Result[struct{}]
	CreateMilestone(ctx context.Context, actor coreports.UserID, tenantID coreports.TenantID, projectID string, input MilestoneInput) mo.Result[domain.Milestone]
	GetMilestone(ctx context.Context, actor coreports.UserID, tenantID coreports.TenantID, projectID, milestoneID string) mo.Result[domain.Milestone]
	ListMilestones(ctx context.Context, actor coreports.UserID, tenantID coreports.TenantID, projectID string, page, pageSize int) mo.Result[MilestonePage]
	UpdateMilestone(ctx context.Context, actor coreports.UserID, tenantID coreports.TenantID, projectID, milestoneID string, input MilestoneInput) mo.Result[domain.Milestone]
	DeleteMilestone(ctx context.Context, actor coreports.UserID, tenantID coreports.TenantID, projectID, milestoneID string) mo.Result[struct{}]
}

// TenantProjectRepository persists projects and milestones inside the bound tenant transaction.
type TenantProjectRepository interface {
	CreateProject(ctx context.Context, tenantID coreports.TenantID, project domain.Project) error
	GetProject(ctx context.Context, tenantID coreports.TenantID, projectID string) (domain.Project, error)
	ListProjects(ctx context.Context, tenantID coreports.TenantID, offset, limit int) ([]domain.Project, error)
	CountProjects(ctx context.Context, tenantID coreports.TenantID) (int, error)
	UpdateProject(ctx context.Context, tenantID coreports.TenantID, project domain.Project) (domain.Project, error)
	DeleteProject(ctx context.Context, tenantID coreports.TenantID, projectID string) error
	LockProject(ctx context.Context, tenantID coreports.TenantID, projectID string) error
	CreateMilestone(ctx context.Context, tenantID coreports.TenantID, milestone domain.Milestone) error
	GetMilestone(ctx context.Context, tenantID coreports.TenantID, projectID, milestoneID string) (domain.Milestone, error)
	ListMilestones(ctx context.Context, tenantID coreports.TenantID, projectID string, offset, limit int) ([]domain.Milestone, error)
	CountMilestones(ctx context.Context, tenantID coreports.TenantID, projectID string) (int, error)
	UpdateMilestone(ctx context.Context, tenantID coreports.TenantID, milestone domain.Milestone) (domain.Milestone, error)
	DeleteMilestone(ctx context.Context, tenantID coreports.TenantID, projectID, milestoneID string) error
}
