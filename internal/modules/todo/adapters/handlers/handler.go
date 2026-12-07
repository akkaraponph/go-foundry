package handlers

import (
	"context"
	"go-foundry/internal/modules/todo/adapters/handlers/dto"
	"strings"

	middlewares "go-foundry/internal/adapters/http/middlewares"
	httputils "go-foundry/internal/adapters/http/utils"
	coreports "go-foundry/internal/modules/core/ports"
	"go-foundry/internal/modules/todo/ports"
	"go-foundry/internal/platform/httpresponse"

	"github.com/gofiber/fiber/v3"
)

const (
	maxTitleLength       = 200
	maxDescriptionLength = 2000
)

// TodoHandler serves workspace-scoped todo HTTP endpoints.
type TodoHandler struct {
	auth  ports.Authorizer
	todos ports.TenantTodoService
}

// NewTodoHandler constructs a workspace-scoped todo HTTP handler.
func NewTodoHandler(auth ports.Authorizer, todos ports.TenantTodoService) *TodoHandler {
	return &TodoHandler{auth: auth, todos: todos}
}

// RegisterTenantRoutes mounts workspace-scoped todo routes under /workspaces/:workspaceID/todos.
func RegisterTenantRoutes(router fiber.Router, h *TodoHandler) {
	router.Get("/workspaces/:workspaceID/todos", h.List)
	router.Post("/workspaces/:workspaceID/todos", h.Create)
	router.Get("/workspaces/:workspaceID/todos/:id", h.GetByID)
	router.Put("/workspaces/:workspaceID/todos/:id", h.Update)
	router.Delete("/workspaces/:workspaceID/todos/:id", h.Delete)
}

func (h *TodoHandler) Create(c fiber.Ctx) error {
	actor, err := middlewares.ActorFromCtx(c)
	if err != nil {
		return err
	}
	wsID, err := httputils.BindPathParam(c, "workspaceID", "invalid workspace id")
	if err != nil {
		return err
	}
	var req dto.TodoRequest
	if err := httputils.DecodeStrictJSON(c, &req); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(c.Context(), httputils.RequestTimeout)
	defer cancel()
	input, err := h.validateTodoInput(ctx, actor, coreports.TenantID(wsID), req)
	if err != nil {
		return err
	}
	created, err := h.todos.Create(ctx, actor, coreports.TenantID(wsID), input).Get()
	if err != nil {
		return err
	}
	return httpresponse.Created(c, dto.TodoFromDomain(created), "todo created")
}

func (h *TodoHandler) GetByID(c fiber.Ctx) error {
	actor, err := middlewares.ActorFromCtx(c)
	if err != nil {
		return err
	}
	wsID, err := httputils.BindPathParam(c, "workspaceID", "invalid workspace id")
	if err != nil {
		return err
	}
	id, err := httputils.BindPathParam(c, "id", "invalid todo id")
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(c.Context(), httputils.RequestTimeout)
	defer cancel()
	todo, err := h.todos.GetByID(ctx, actor, coreports.TenantID(wsID), id).Get()
	if err != nil {
		return err
	}
	return httpresponse.OK(c, dto.TodoFromDomain(todo), "todo retrieved")
}

func (h *TodoHandler) List(c fiber.Ctx) error {
	actor, err := middlewares.ActorFromCtx(c)
	if err != nil {
		return err
	}
	wsID, err := httputils.BindPathParam(c, "workspaceID", "invalid workspace id")
	if err != nil {
		return err
	}
	page, pageSize, err := httputils.BindPagination(c)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(c.Context(), httputils.RequestTimeout)
	defer cancel()
	result, err := h.todos.List(ctx, actor, coreports.TenantID(wsID), page, pageSize).Get()
	if err != nil {
		return err
	}
	return httpresponse.PageMappedWithCount(c, result.Items, dto.TodoFromDomain, "todos retrieved", page, pageSize, result.Count)
}

func (h *TodoHandler) Update(c fiber.Ctx) error {
	actor, err := middlewares.ActorFromCtx(c)
	if err != nil {
		return err
	}
	wsID, err := httputils.BindPathParam(c, "workspaceID", "invalid workspace id")
	if err != nil {
		return err
	}
	id, err := httputils.BindPathParam(c, "id", "invalid todo id")
	if err != nil {
		return err
	}
	var req dto.TodoRequest
	if err := httputils.DecodeStrictJSON(c, &req); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(c.Context(), httputils.RequestTimeout)
	defer cancel()
	input, err := h.validateTodoInput(ctx, actor, coreports.TenantID(wsID), req)
	if err != nil {
		return err
	}
	updated, err := h.todos.Update(ctx, actor, coreports.TenantID(wsID), id, input).Get()
	if err != nil {
		return err
	}
	return httpresponse.OK(c, dto.TodoFromDomain(updated), "todo updated")
}

func (h *TodoHandler) Delete(c fiber.Ctx) error {
	actor, err := middlewares.ActorFromCtx(c)
	if err != nil {
		return err
	}
	wsID, err := httputils.BindPathParam(c, "workspaceID", "invalid workspace id")
	if err != nil {
		return err
	}
	id, err := httputils.BindPathParam(c, "id", "invalid todo id")
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(c.Context(), httputils.RequestTimeout)
	defer cancel()
	if _, err := h.todos.Delete(ctx, actor, coreports.TenantID(wsID), id).Get(); err != nil {
		return err
	}
	return httpresponse.NoContent(c)
}

func (h *TodoHandler) validateTodoInput(
	ctx context.Context,
	actor coreports.UserID,
	wsID coreports.TenantID,
	req dto.TodoRequest,
) (ports.TodoInput, error) {
	var title string
	if req.Title != nil {
		title = strings.TrimSpace(*req.Title)
	}
	desc := strings.TrimSpace(req.Description)
	if req.Title == nil || title == "" || len(title) > maxTitleLength || len(desc) > maxDescriptionLength {
		if _, authErr := h.auth.Require(ctx, actor, wsID, coreports.PermissionResourcesWrite); authErr != nil {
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
