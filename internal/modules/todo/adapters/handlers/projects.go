package handlers

import (
	"context"
	"strings"
	"time"

	httputils "go-foundry/internal/adapters/http/utils"
	coreports "go-foundry/internal/modules/core/ports"
	"go-foundry/internal/modules/todo/adapters/handlers/dto"
	"go-foundry/internal/modules/todo/domain"
	"go-foundry/internal/modules/todo/ports"
	"go-foundry/internal/platform/httpresponse"

	"github.com/gofiber/fiber/v3"
)

type ProjectHandler struct {
	auth     ports.Authorizer
	projects ports.TenantProjectService
}

func NewProjectHandler(auth ports.Authorizer, projects ports.TenantProjectService) *ProjectHandler {
	return &ProjectHandler{auth: auth, projects: projects}
}

func RegisterProjectRoutes(router fiber.Router, h *ProjectHandler) {
	const projects = "/workspaces/:workspaceID/projects"
	const project = projects + "/:projectID"
	const milestones = project + "/milestones"
	const milestone = milestones + "/:milestoneID"
	router.Post(projects, h.CreateProject)
	router.Get(projects, h.ListProjects)
	router.Get(project, h.GetProject)
	router.Put(project, h.UpdateProject)
	router.Delete(project, h.DeleteProject)
	router.Post(milestones, h.CreateMilestone)
	router.Get(milestones, h.ListMilestones)
	router.Get(milestone, h.GetMilestone)
	router.Put(milestone, h.UpdateMilestone)
	router.Delete(milestone, h.DeleteMilestone)
}

func (h *ProjectHandler) CreateProject(c fiber.Ctx) error {
	actor, workspace, err := bindWorkspaceActor(c)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(c.Context(), httputils.RequestTimeout)
	defer cancel()
	input, err := h.bindProjectInput(c, ctx, actor, workspace)
	if err != nil {
		return err
	}
	project, err := h.projects.CreateProject(ctx, actor, workspace, input).Get()
	if err != nil {
		return err
	}
	return httpresponse.Created(c, dto.ProjectFromDomain(project), "project created")
}

func (h *ProjectHandler) GetProject(c fiber.Ctx) error {
	scope, err := bindProjectScope(c)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(c.Context(), httputils.RequestTimeout)
	defer cancel()
	project, err := h.projects.GetProject(ctx, scope.actor, scope.workspace, scope.projectID).Get()
	if err != nil {
		return err
	}
	return httpresponse.OK(c, dto.ProjectFromDomain(project), "project retrieved")
}

func (h *ProjectHandler) ListProjects(c fiber.Ctx) error {
	actor, workspace, err := bindWorkspaceActor(c)
	if err != nil {
		return err
	}
	page, size, err := httputils.BindPagination(c)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(c.Context(), httputils.RequestTimeout)
	defer cancel()
	result, err := h.projects.ListProjects(ctx, actor, workspace, page, size).Get()
	if err != nil {
		return err
	}
	return httpresponse.PageMappedWithCount(c, result.Items, dto.ProjectFromDomain, "projects retrieved", page, size, result.Count)
}

func (h *ProjectHandler) UpdateProject(c fiber.Ctx) error {
	scope, err := bindProjectScope(c)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(c.Context(), httputils.RequestTimeout)
	defer cancel()
	input, err := h.bindProjectInput(c, ctx, scope.actor, scope.workspace)
	if err != nil {
		return err
	}
	project, err := h.projects.UpdateProject(ctx, scope.actor, scope.workspace, scope.projectID, input).Get()
	if err != nil {
		return err
	}
	return httpresponse.OK(c, dto.ProjectFromDomain(project), "project updated")
}

func (h *ProjectHandler) DeleteProject(c fiber.Ctx) error {
	scope, err := bindProjectScope(c)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(c.Context(), httputils.RequestTimeout)
	defer cancel()
	if _, err := h.projects.DeleteProject(ctx, scope.actor, scope.workspace, scope.projectID).Get(); err != nil {
		return err
	}
	return httpresponse.NoContent(c)
}

func (h *ProjectHandler) CreateMilestone(c fiber.Ctx) error {
	scope, err := bindProjectScope(c)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(c.Context(), httputils.RequestTimeout)
	defer cancel()
	input, err := h.bindMilestoneInput(c, ctx, scope)
	if err != nil {
		return err
	}
	milestone, err := h.projects.CreateMilestone(ctx, scope.actor, scope.workspace, scope.projectID, input).Get()
	if err != nil {
		return err
	}
	return httpresponse.Created(c, dto.MilestoneFromDomain(milestone), "milestone created")
}

func (h *ProjectHandler) GetMilestone(c fiber.Ctx) error {
	scope, milestoneID, err := bindMilestoneScope(c)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(c.Context(), httputils.RequestTimeout)
	defer cancel()
	milestone, err := h.projects.GetMilestone(ctx, scope.actor, scope.workspace, scope.projectID, milestoneID).Get()
	if err != nil {
		return err
	}
	return httpresponse.OK(c, dto.MilestoneFromDomain(milestone), "milestone retrieved")
}

func (h *ProjectHandler) ListMilestones(c fiber.Ctx) error {
	scope, err := bindProjectScope(c)
	if err != nil {
		return err
	}
	page, size, err := httputils.BindPagination(c)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(c.Context(), httputils.RequestTimeout)
	defer cancel()
	result, err := h.projects.ListMilestones(ctx, scope.actor, scope.workspace, scope.projectID, page, size).Get()
	if err != nil {
		return err
	}
	return httpresponse.PageMappedWithCount(c, result.Items, dto.MilestoneFromDomain, "milestones retrieved", page, size, result.Count)
}

func (h *ProjectHandler) UpdateMilestone(c fiber.Ctx) error {
	scope, milestoneID, err := bindMilestoneScope(c)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(c.Context(), httputils.RequestTimeout)
	defer cancel()
	input, err := h.bindMilestoneInput(c, ctx, scope)
	if err != nil {
		return err
	}
	milestone, err := h.projects.UpdateMilestone(ctx, scope.actor, scope.workspace, scope.projectID, milestoneID, input).Get()
	if err != nil {
		return err
	}
	return httpresponse.OK(c, dto.MilestoneFromDomain(milestone), "milestone updated")
}

func (h *ProjectHandler) DeleteMilestone(c fiber.Ctx) error {
	scope, milestoneID, err := bindMilestoneScope(c)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(c.Context(), httputils.RequestTimeout)
	defer cancel()
	if _, err := h.projects.DeleteMilestone(ctx, scope.actor, scope.workspace, scope.projectID, milestoneID).Get(); err != nil {
		return err
	}
	return httpresponse.NoContent(c)
}

type projectScope struct {
	actor     coreports.UserID
	workspace coreports.TenantID
	projectID string
}

func bindProjectScope(c fiber.Ctx) (projectScope, error) {
	actor, workspace, err := bindWorkspaceActor(c)
	if err != nil {
		return projectScope{}, err
	}
	projectID, err := bindResourceID(c, "projectID", "invalid project id")
	return projectScope{actor: actor, workspace: workspace, projectID: projectID}, err
}

func bindMilestoneScope(c fiber.Ctx) (projectScope, string, error) {
	scope, err := bindProjectScope(c)
	if err != nil {
		return projectScope{}, "", err
	}
	id, err := bindResourceID(c, "milestoneID", "invalid milestone id")
	return scope, id, err
}

func (h *ProjectHandler) bindProjectInput(c fiber.Ctx, ctx context.Context, actor coreports.UserID, workspace coreports.TenantID) (ports.ProjectInput, error) {
	var req dto.ProjectRequest
	if err := httputils.DecodeStrictJSON(c, &req); err != nil {
		return ports.ProjectInput{}, err
	}
	input := ports.ProjectInput{Name: req.Name, Description: req.Description}
	if req.Status != nil {
		input.Status = domain.ProjectStatus(strings.TrimSpace(*req.Status))
		if input.Status == "" {
			return ports.ProjectInput{}, resourceValidationError(ctx, h.auth, actor, workspace, domain.ErrInvalidProjectStatus.Error())
		}
	}
	normalized, err := input.Normalize()
	if err != nil {
		return ports.ProjectInput{}, resourceValidationError(ctx, h.auth, actor, workspace, err.Error())
	}
	return normalized, nil
}

func (h *ProjectHandler) bindMilestoneInput(c fiber.Ctx, ctx context.Context, scope projectScope) (ports.MilestoneInput, error) {
	var req dto.MilestoneRequest
	if err := httputils.DecodeStrictJSON(c, &req); err != nil {
		return ports.MilestoneInput{}, err
	}
	input := ports.MilestoneInput{Title: req.Title, Description: req.Description, Completed: bool(req.Completed)}
	if req.DueAt != nil {
		due, err := time.Parse(time.RFC3339Nano, strings.TrimSpace(*req.DueAt))
		if err != nil {
			return ports.MilestoneInput{}, resourceValidationError(ctx, h.auth, scope.actor, scope.workspace, "invalid milestone due_at")
		}
		input.DueAt = &due
	}
	normalized, err := input.Normalize()
	if err != nil {
		return ports.MilestoneInput{}, resourceValidationError(ctx, h.auth, scope.actor, scope.workspace, err.Error())
	}
	return normalized, nil
}
