package handlers

import (
	"context"
	"golang-hexagonal-base/internal/modules/todo/adapters/handlers/dto"
	"strings"

	"github.com/gofiber/fiber/v3"
	"golang-hexagonal-base/internal/adapters/http/tenanthttp"
	tenant "golang-hexagonal-base/internal/modules/tenant/domain"
	"golang-hexagonal-base/internal/modules/todo/ports"
	"golang-hexagonal-base/internal/platform/httpresponse"
)

const (
	maxTitleLength       = 200
	maxDescriptionLength = 2000
)

// Handler serves workspace-scoped todo HTTP endpoints.
type Handler struct {
	auth  ports.Authorizer
	todos ports.TenantTodoService
}

// NewHandler constructs a workspace-scoped todo HTTP handler.
func NewHandler(auth ports.Authorizer, todos ports.TenantTodoService) *Handler {
	return &Handler{auth: auth, todos: todos}
}

// RegisterTenantRoutes mounts workspace-scoped todo routes under /workspaces/:workspaceID/todos.
func RegisterTenantRoutes(router fiber.Router, h *Handler) {
	router.Get("/workspaces/:workspaceID/todos", h.List)
	router.Post("/workspaces/:workspaceID/todos", h.Create)
	router.Get("/workspaces/:workspaceID/todos/:id", h.GetByID)
	router.Put("/workspaces/:workspaceID/todos/:id", h.Update)
	router.Delete("/workspaces/:workspaceID/todos/:id", h.Delete)
}

func (h *Handler) Create(c fiber.Ctx) error {
	actor, err := tenanthttp.ActorFromCtx(c)
	if err != nil {
		return err
	}
	wsID, err := tenanthttp.BindPathParam(c, "workspaceID", "invalid workspace id")
	if err != nil {
		return err
	}
	var req dto.TodoRequest
	if err := tenanthttp.DecodeStrictJSON(c, &req); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(c.Context(), tenanthttp.RequestTimeout)
	defer cancel()
	input, err := h.validateTodoInput(ctx, actor, tenant.TenantID(wsID), req)
	if err != nil {
		return err
	}
	created, err := h.todos.Create(ctx, actor, tenant.TenantID(wsID), input).Get()
	if err != nil {
		return err
	}
	return httpresponse.Created(c, dto.TodoFromDomain(created), "todo created")
}

func (h *Handler) GetByID(c fiber.Ctx) error {
	actor, err := tenanthttp.ActorFromCtx(c)
	if err != nil {
		return err
	}
	wsID, err := tenanthttp.BindPathParam(c, "workspaceID", "invalid workspace id")
	if err != nil {
		return err
	}
	id, err := tenanthttp.BindPathParam(c, "id", "invalid todo id")
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(c.Context(), tenanthttp.RequestTimeout)
	defer cancel()
	todo, err := h.todos.GetByID(ctx, actor, tenant.TenantID(wsID), id).Get()
	if err != nil {
		return err
	}
	return httpresponse.OK(c, dto.TodoFromDomain(todo), "todo retrieved")
}

func (h *Handler) List(c fiber.Ctx) error {
	actor, err := tenanthttp.ActorFromCtx(c)
	if err != nil {
		return err
	}
	wsID, err := tenanthttp.BindPathParam(c, "workspaceID", "invalid workspace id")
	if err != nil {
		return err
	}
	page, pageSize, err := tenanthttp.BindPagination(c)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(c.Context(), tenanthttp.RequestTimeout)
	defer cancel()
	result, err := h.todos.List(ctx, actor, tenant.TenantID(wsID), page, pageSize).Get()
	if err != nil {
		return err
	}
	return httpresponse.PageMappedWithCount(c, result.Items, dto.TodoFromDomain, "todos retrieved", page, pageSize, result.Count)
}

func (h *Handler) Update(c fiber.Ctx) error {
	actor, err := tenanthttp.ActorFromCtx(c)
	if err != nil {
		return err
	}
	wsID, err := tenanthttp.BindPathParam(c, "workspaceID", "invalid workspace id")
	if err != nil {
		return err
	}
	id, err := tenanthttp.BindPathParam(c, "id", "invalid todo id")
	if err != nil {
		return err
	}
	var req dto.TodoRequest
	if err := tenanthttp.DecodeStrictJSON(c, &req); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(c.Context(), tenanthttp.RequestTimeout)
	defer cancel()
	input, err := h.validateTodoInput(ctx, actor, tenant.TenantID(wsID), req)
	if err != nil {
		return err
	}
	updated, err := h.todos.Update(ctx, actor, tenant.TenantID(wsID), id, input).Get()
	if err != nil {
		return err
	}
	return httpresponse.OK(c, dto.TodoFromDomain(updated), "todo updated")
}

func (h *Handler) Delete(c fiber.Ctx) error {
	actor, err := tenanthttp.ActorFromCtx(c)
	if err != nil {
		return err
	}
	wsID, err := tenanthttp.BindPathParam(c, "workspaceID", "invalid workspace id")
	if err != nil {
		return err
	}
	id, err := tenanthttp.BindPathParam(c, "id", "invalid todo id")
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(c.Context(), tenanthttp.RequestTimeout)
	defer cancel()
	if _, err := h.todos.Delete(ctx, actor, tenant.TenantID(wsID), id).Get(); err != nil {
		return err
	}
	return httpresponse.NoContent(c)
}

func (h *Handler) validateTodoInput(
	ctx context.Context,
	actor tenant.UserID,
	wsID tenant.TenantID,
	req dto.TodoRequest,
) (ports.TodoInput, error) {
	var title string
	if req.Title != nil {
		title = strings.TrimSpace(*req.Title)
	}
	desc := strings.TrimSpace(req.Description)
	if req.Title == nil || title == "" || len(title) > maxTitleLength || len(desc) > maxDescriptionLength {
		if _, authErr := h.auth.Require(ctx, actor, wsID, tenant.PermissionResourcesWrite); authErr != nil {
			return ports.TodoInput{}, authErr
		}
		return ports.TodoInput{}, fiber.NewError(fiber.StatusUnprocessableEntity, "invalid todo title or description")
	}
	return ports.TodoInput{
		Title:       strings.Clone(title),
		Description: strings.Clone(desc),
		Completed:   bool(req.Completed),
	}, nil
}
