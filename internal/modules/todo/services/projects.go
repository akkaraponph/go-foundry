package services

import (
	"context"
	"time"

	coreports "go-foundry/internal/modules/core/ports"
	"go-foundry/internal/modules/todo/domain"
	"go-foundry/internal/modules/todo/ports"
	"go-foundry/internal/platform/database/store"
	apperrors "go-foundry/internal/shared/errors"
	"go-foundry/internal/shared/helpers"
	"go-foundry/internal/shared/pagination"

	"github.com/samber/mo"
)

var (
	errInvalidProjectID   = apperrors.Invalid("project.invalid_id", "invalid project id")
	errInvalidMilestoneID = apperrors.Invalid("milestone.invalid_id", "invalid milestone id")
)

var _ ports.TenantProjectService = (*ProjectService)(nil)

type ProjectService struct {
	auth ports.Authorizer
	uow  *store.UnitOfWork
	repo ports.TenantProjectRepository
}

func NewProjectService(auth ports.Authorizer, uow *store.UnitOfWork, repo ports.TenantProjectRepository) ports.TenantProjectService {
	return &ProjectService{auth: auth, uow: uow, repo: repo}
}

func (s *ProjectService) CreateProject(ctx context.Context, actor coreports.UserID, tenantID coreports.TenantID, input ports.ProjectInput) mo.Result[domain.Project] {
	return projectWork(ctx, s, actor, tenantID, coreports.PermissionResourcesWrite, func(txCtx context.Context, tid coreports.TenantID) (domain.Project, error) {
		details, err := input.Normalize()
		if err != nil {
			return domain.Project{}, apperrors.Invalid("project.invalid", err.Error()).Wrap(err)
		}
		if details.Status == "" {
			details.Status = domain.ProjectActive
		}
		now := helpers.WithClock().UTC().Truncate(time.Microsecond)
		project := domain.Project{
			ID: helpers.WithIDGenerator(), WorkspaceID: string(tid), Name: details.Name,
			Description: details.Description, Status: details.Status, CreatedAt: now, UpdatedAt: now,
		}
		return project, s.repo.CreateProject(txCtx, tid, project)
	})
}

func (s *ProjectService) GetProject(ctx context.Context, actor coreports.UserID, tenantID coreports.TenantID, projectID string) mo.Result[domain.Project] {
	return projectWork(ctx, s, actor, tenantID, coreports.PermissionResourcesRead, func(txCtx context.Context, tid coreports.TenantID) (domain.Project, error) {
		id, ok := domain.NormalizeResourceID(projectID)
		if !ok {
			return domain.Project{}, errInvalidProjectID
		}
		return s.repo.GetProject(txCtx, tid, id)
	})
}

func (s *ProjectService) ListProjects(ctx context.Context, actor coreports.UserID, tenantID coreports.TenantID, page, pageSize int) mo.Result[ports.ProjectPage] {
	page, pageSize = pagination.Normalize(page, pageSize)
	return projectWork(ctx, s, actor, tenantID, coreports.PermissionResourcesRead, func(txCtx context.Context, tid coreports.TenantID) (ports.ProjectPage, error) {
		count, err := s.repo.CountProjects(txCtx, tid)
		if err != nil {
			return ports.ProjectPage{}, err
		}
		start, end := pagination.Bounds(count, page, pageSize)
		items := []domain.Project{}
		if start < end {
			items, err = s.repo.ListProjects(txCtx, tid, start, pageSize)
		}
		return ports.ProjectPage{Items: items, Count: count}, err
	})
}

func (s *ProjectService) UpdateProject(ctx context.Context, actor coreports.UserID, tenantID coreports.TenantID, projectID string, input ports.ProjectInput) mo.Result[domain.Project] {
	return projectWork(ctx, s, actor, tenantID, coreports.PermissionResourcesWrite, func(txCtx context.Context, tid coreports.TenantID) (domain.Project, error) {
		id, ok := domain.NormalizeResourceID(projectID)
		if !ok {
			return domain.Project{}, errInvalidProjectID
		}
		details, err := input.Normalize()
		if err != nil {
			return domain.Project{}, apperrors.Invalid("project.invalid", err.Error()).Wrap(err)
		}
		return s.repo.UpdateProject(txCtx, tid, domain.Project{
			ID: id, Name: details.Name, Description: details.Description, Status: details.Status,
			UpdatedAt: helpers.WithClock().UTC(),
		})
	})
}

func (s *ProjectService) DeleteProject(ctx context.Context, actor coreports.UserID, tenantID coreports.TenantID, projectID string) mo.Result[struct{}] {
	return projectWork(ctx, s, actor, tenantID, coreports.PermissionResourcesWrite, func(txCtx context.Context, tid coreports.TenantID) (struct{}, error) {
		id, ok := domain.NormalizeResourceID(projectID)
		if !ok {
			return struct{}{}, errInvalidProjectID
		}
		return struct{}{}, s.repo.DeleteProject(txCtx, tid, id)
	})
}

func (s *ProjectService) CreateMilestone(ctx context.Context, actor coreports.UserID, tenantID coreports.TenantID, projectID string, input ports.MilestoneInput) mo.Result[domain.Milestone] {
	return projectWork(ctx, s, actor, tenantID, coreports.PermissionResourcesWrite, func(txCtx context.Context, tid coreports.TenantID) (domain.Milestone, error) {
		parent, ok := domain.NormalizeResourceID(projectID)
		if !ok {
			return domain.Milestone{}, errInvalidProjectID
		}
		details, err := input.Normalize()
		if err != nil {
			return domain.Milestone{}, apperrors.Invalid("milestone.invalid", err.Error()).Wrap(err)
		}
		if err := s.repo.LockProject(txCtx, tid, parent); err != nil {
			return domain.Milestone{}, err
		}
		milestone := domain.Milestone{
			ID: helpers.WithIDGenerator(), ProjectID: parent, WorkspaceID: string(tid),
			Title: details.Title, Description: details.Description, DueAt: details.DueAt, Completed: details.Completed,
		}
		return milestone, s.repo.CreateMilestone(txCtx, tid, milestone)
	})
}

func (s *ProjectService) GetMilestone(ctx context.Context, actor coreports.UserID, tenantID coreports.TenantID, projectID, milestoneID string) mo.Result[domain.Milestone] {
	return projectWork(ctx, s, actor, tenantID, coreports.PermissionResourcesRead, func(txCtx context.Context, tid coreports.TenantID) (domain.Milestone, error) {
		project, milestone, err := milestoneIDs(projectID, milestoneID)
		if err != nil {
			return domain.Milestone{}, err
		}
		return s.repo.GetMilestone(txCtx, tid, project, milestone)
	})
}

func (s *ProjectService) ListMilestones(ctx context.Context, actor coreports.UserID, tenantID coreports.TenantID, projectID string, page, pageSize int) mo.Result[ports.MilestonePage] {
	page, pageSize = pagination.Normalize(page, pageSize)
	return projectWork(ctx, s, actor, tenantID, coreports.PermissionResourcesRead, func(txCtx context.Context, tid coreports.TenantID) (ports.MilestonePage, error) {
		project, ok := domain.NormalizeResourceID(projectID)
		if !ok {
			return ports.MilestonePage{}, errInvalidProjectID
		}
		if err := s.repo.LockProject(txCtx, tid, project); err != nil {
			return ports.MilestonePage{}, err
		}
		count, err := s.repo.CountMilestones(txCtx, tid, project)
		if err != nil {
			return ports.MilestonePage{}, err
		}
		start, end := pagination.Bounds(count, page, pageSize)
		items := []domain.Milestone{}
		if start < end {
			items, err = s.repo.ListMilestones(txCtx, tid, project, start, pageSize)
		}
		return ports.MilestonePage{Items: items, Count: count}, err
	})
}

func (s *ProjectService) UpdateMilestone(ctx context.Context, actor coreports.UserID, tenantID coreports.TenantID, projectID, milestoneID string, input ports.MilestoneInput) mo.Result[domain.Milestone] {
	return projectWork(ctx, s, actor, tenantID, coreports.PermissionResourcesWrite, func(txCtx context.Context, tid coreports.TenantID) (domain.Milestone, error) {
		project, milestone, err := milestoneIDs(projectID, milestoneID)
		if err != nil {
			return domain.Milestone{}, err
		}
		details, err := input.Normalize()
		if err != nil {
			return domain.Milestone{}, apperrors.Invalid("milestone.invalid", err.Error()).Wrap(err)
		}
		return s.repo.UpdateMilestone(txCtx, tid, domain.Milestone{
			ID: milestone, ProjectID: project, Title: details.Title, Description: details.Description,
			DueAt: details.DueAt, Completed: details.Completed,
		})
	})
}

func (s *ProjectService) DeleteMilestone(ctx context.Context, actor coreports.UserID, tenantID coreports.TenantID, projectID, milestoneID string) mo.Result[struct{}] {
	return projectWork(ctx, s, actor, tenantID, coreports.PermissionResourcesWrite, func(txCtx context.Context, tid coreports.TenantID) (struct{}, error) {
		project, milestone, err := milestoneIDs(projectID, milestoneID)
		if err != nil {
			return struct{}{}, err
		}
		return struct{}{}, s.repo.DeleteMilestone(txCtx, tid, project, milestone)
	})
}

func milestoneIDs(projectID, milestoneID string) (string, string, error) {
	project, ok := domain.NormalizeResourceID(projectID)
	if !ok {
		return "", "", errInvalidProjectID
	}
	milestone, ok := domain.NormalizeResourceID(milestoneID)
	if !ok {
		return "", "", errInvalidMilestoneID
	}
	return project, milestone, nil
}

// projectWork applies the same workspace authorization and transaction binding
// to each project and milestone use case.
func projectWork[T any](ctx context.Context, s *ProjectService, actor coreports.UserID, tenantID coreports.TenantID, permission coreports.Permission, useCase func(context.Context, coreports.TenantID) (T, error)) mo.Result[T] {
	access, err := s.auth.Require(ctx, actor, tenantID, permission)
	if err != nil {
		return mo.Err[T](err)
	}
	var out T
	if err := s.uow.UnitOfWork(ctx, func(txCtx context.Context) error {
		txCtx, err := helpers.BindTenant(txCtx, s.uow, access)
		if err != nil {
			return err
		}
		result, err := useCase(txCtx, access.TenantID)
		if err != nil {
			return err
		}
		out = result
		return nil
	}); err != nil {
		return mo.Err[T](err)
	}
	return mo.Ok(out)
}
