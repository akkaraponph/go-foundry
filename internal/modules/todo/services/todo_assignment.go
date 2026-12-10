package services

import (
	"context"

	coredomain "go-foundry/internal/modules/core/domain"
	coreports "go-foundry/internal/modules/core/ports"
	"go-foundry/internal/modules/todo/domain"
	"go-foundry/internal/modules/todo/ports"
	apperrors "go-foundry/internal/shared/errors"
)

var errMilestoneRequiresProject = apperrors.Invalid("todo.milestone_requires_project", "milestone requires a project")

func (s *TodoService) assignTodo(ctx context.Context, tenantID coreports.TenantID, todo *coredomain.Todo, existing coredomain.Todo, input ports.TodoInput) (*ports.PreviousTodoAssignment, error) {
	projectSet := input.ProjectIDSet || input.ProjectID != nil
	milestoneSet := input.MilestoneIDSet || input.MilestoneID != nil
	if !projectSet && !milestoneSet {
		return nil, nil
	}

	todo.ProjectID = existing.ProjectID
	todo.MilestoneID = existing.MilestoneID
	if projectSet {
		todo.ProjectID = nil
		if input.ProjectID != nil {
			id, ok := domain.NormalizeResourceID(*input.ProjectID)
			if !ok {
				return nil, errInvalidProjectID
			}
			todo.ProjectID = &id
		}
		if todo.ProjectID == nil || existing.ProjectID == nil || *todo.ProjectID != *existing.ProjectID {
			todo.MilestoneID = nil
		}
	}
	if milestoneSet {
		todo.MilestoneID = nil
		if input.MilestoneID != nil {
			id, ok := domain.NormalizeResourceID(*input.MilestoneID)
			if !ok {
				return nil, errInvalidMilestoneID
			}
			todo.MilestoneID = &id
		}
	}

	previous := &ports.PreviousTodoAssignment{ProjectID: existing.ProjectID, MilestoneID: existing.MilestoneID}
	if todo.ProjectID == nil {
		if todo.MilestoneID != nil {
			return nil, errMilestoneRequiresProject
		}
		return previous, nil
	}
	// Lock parents in project-then-milestone order before writing the todo.
	if err := s.repo.LockProject(ctx, tenantID, *todo.ProjectID); err != nil {
		return nil, err
	}
	if todo.MilestoneID != nil {
		if err := s.repo.LockMilestone(ctx, tenantID, *todo.ProjectID, *todo.MilestoneID); err != nil {
			return nil, err
		}
	}
	return previous, nil
}
