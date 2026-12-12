package handlers

import (
	"context"
	"strconv"
	"strings"
	"time"

	middlewares "go-foundry/internal/adapters/http/middlewares"
	httputils "go-foundry/internal/adapters/http/utils"
	coredomain "go-foundry/internal/modules/core/domain"
	coreports "go-foundry/internal/modules/core/ports"
	"go-foundry/internal/modules/todo/adapters/handlers/dto"
	"go-foundry/internal/modules/todo/domain"
	"go-foundry/internal/modules/todo/ports"
	"go-foundry/internal/platform/httpresponse"
	"go-foundry/internal/shared/pagination"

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
	filter, page, pageSize, err := bindTodoListQuery(c)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(c.Context(), httputils.RequestTimeout)
	defer cancel()
	result, err := h.todos.ListFiltered(ctx, actor, coreports.TenantID(wsID), filter, page, pageSize).Get()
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
	var assigneeID *string
	if req.AssigneeID != nil {
		trimmed := strings.TrimSpace(*req.AssigneeID)
		if trimmed == "" {
			if _, authErr := h.auth.Require(ctx, actor, wsID, coreports.PermissionResourcesWrite); authErr != nil {
				return ports.TodoInput{}, authErr
			}
			return ports.TodoInput{}, fiber.NewError(fiber.StatusUnprocessableEntity, "invalid todo assignee")
		}
		cloned := strings.Clone(trimmed)
		assigneeID = &cloned
	}
	var dueAt *time.Time
	if req.DueAt != nil {
		rawDue := strings.TrimSpace(*req.DueAt)
		parsed, err := time.Parse(time.RFC3339Nano, rawDue)
		if rawDue == "" || err != nil {
			if _, authErr := h.auth.Require(ctx, actor, wsID, coreports.PermissionResourcesWrite); authErr != nil {
				return ports.TodoInput{}, authErr
			}
			return ports.TodoInput{}, fiber.NewError(fiber.StatusUnprocessableEntity, "invalid todo due_at")
		}
		utc := parsed.UTC()
		dueAt = &utc
	}
	projectID, valid := normalizeTodoReference(req.ProjectID.Value)
	if !valid {
		return ports.TodoInput{}, resourceValidationError(ctx, h.auth, actor, wsID, "invalid project_id")
	}
	milestoneID, valid := normalizeTodoReference(req.MilestoneID.Value)
	if !valid {
		return ports.TodoInput{}, resourceValidationError(ctx, h.auth, actor, wsID, "invalid milestone_id")
	}
	var rule *coredomain.Recurrence
	if r := req.Recurrence.Value; r != nil {
		rule = &coredomain.Recurrence{Frequency: r.Frequency, Interval: r.Interval, EndsOn: r.EndsOn}
		if rule.Validate(dueAt) != nil {
			return ports.TodoInput{}, resourceValidationError(ctx, h.auth, actor, wsID, "invalid recurrence or missing due date")
		}
	}
	return ports.TodoInput{
		Recurrence: rule, RecurrenceSet: req.Recurrence.Set,
		ProjectID: projectID, MilestoneID: milestoneID,
		ProjectIDSet: req.ProjectID.Set, MilestoneIDSet: req.MilestoneID.Set,
		Title:       strings.Clone(title),
		Description: strings.Clone(desc),
		Completed:   bool(req.Completed),
		AssigneeID:  assigneeID,
		DueAt:       dueAt,
	}, nil
}

func normalizeTodoReference(value *string) (*string, bool) {
	if value == nil {
		return nil, true
	}
	id, valid := domain.NormalizeResourceID(*value)
	return &id, valid
}

func bindTodoListQuery(c fiber.Ctx) (ports.TodoFilter, int, int, error) {
	queries := c.Queries()
	for name := range queries {
		switch name {
		case "search", "sort", "page", "page_size", "label_id", "project_id", "milestone_id", "assignee_id", "unassigned", "completed", "due_before", "due_after", "has_due_date":
		default:
			return ports.TodoFilter{}, 0, 0, fiber.NewError(fiber.StatusBadRequest, "unknown query parameter")
		}
	}

	page, pageSize := 1, pagination.DefaultPageSize
	if rawPage, ok := queries["page"]; ok && rawPage != "" {
		parsed, err := strconv.Atoi(rawPage)
		if err != nil || parsed < 1 {
			return ports.TodoFilter{}, 0, 0, fiber.NewError(fiber.StatusBadRequest, "invalid page")
		}
		page = parsed
	}
	if rawSize, ok := queries["page_size"]; ok && rawSize != "" {
		parsed, err := strconv.Atoi(rawSize)
		if err != nil || parsed < 1 || parsed > pagination.MaxPageSize {
			return ports.TodoFilter{}, 0, 0, fiber.NewError(fiber.StatusBadRequest, "invalid page size")
		}
		pageSize = parsed
	}

	filter := ports.TodoFilter{Search: strings.TrimSpace(strings.Clone(queries["search"])), Sort: strings.Clone(queries["sort"])}
	if !filter.ValidSearchSort() {
		return ports.TodoFilter{}, 0, 0, fiber.NewError(400, "invalid search or sort")
	}
	for _, key := range []string{"search", "sort"} {
		if _, ok := queries[key]; ok && (strings.TrimSpace(queries[key]) == "" || len(c.Request().URI().QueryArgs().PeekMulti(key)) != 1) {
			return ports.TodoFilter{}, 0, 0, fiber.NewError(400, "invalid "+key)
		}
	}
	for _, ref := range []struct {
		name   string
		target **string
	}{
		{"label_id", &filter.LabelID}, {"project_id", &filter.ProjectID}, {"milestone_id", &filter.MilestoneID},
	} {
		if raw, found := queries[ref.name]; found {
			id, valid := domain.NormalizeResourceID(raw)
			if !valid || len(c.Request().URI().QueryArgs().PeekMulti(ref.name)) != 1 {
				return ports.TodoFilter{}, 0, 0, fiber.NewError(fiber.StatusBadRequest, "invalid "+ref.name+" filter")
			}
			cloned := strings.Clone(id)
			*ref.target = &cloned
		}
	}
	if rawAssignee, ok := queries["assignee_id"]; ok {
		trimmed := strings.TrimSpace(rawAssignee)
		if trimmed == "" || strings.ContainsRune(trimmed, 0) {
			return ports.TodoFilter{}, 0, 0, fiber.NewError(fiber.StatusBadRequest, "invalid assignee_id filter")
		}
		cloned := strings.Clone(trimmed)
		filter.AssigneeID = &cloned
	}
	if rawUnassigned, ok := queries["unassigned"]; ok {
		parsed, ok := parseStrictBoolQuery(rawUnassigned)
		if !ok {
			return ports.TodoFilter{}, 0, 0, fiber.NewError(fiber.StatusBadRequest, "invalid unassigned filter")
		}
		filter.Unassigned = &parsed
	}
	if rawCompleted, ok := queries["completed"]; ok {
		parsed, ok := parseStrictBoolQuery(rawCompleted)
		if !ok {
			return ports.TodoFilter{}, 0, 0, fiber.NewError(fiber.StatusBadRequest, "invalid completed filter")
		}
		filter.Completed = &parsed
	}
	if rawHasDue, ok := queries["has_due_date"]; ok {
		parsed, ok := parseStrictBoolQuery(rawHasDue)
		if !ok {
			return ports.TodoFilter{}, 0, 0, fiber.NewError(fiber.StatusBadRequest, "invalid has_due_date filter")
		}
		filter.HasDueDate = &parsed
	}
	if rawBefore, ok := queries["due_before"]; ok {
		parsed, err := time.Parse(time.RFC3339Nano, strings.TrimSpace(rawBefore))
		if err != nil {
			return ports.TodoFilter{}, 0, 0, fiber.NewError(fiber.StatusBadRequest, "invalid due_before filter")
		}
		utc := parsed.UTC()
		filter.DueBefore = &utc
	}
	if rawAfter, ok := queries["due_after"]; ok {
		parsed, err := time.Parse(time.RFC3339Nano, strings.TrimSpace(rawAfter))
		if err != nil {
			return ports.TodoFilter{}, 0, 0, fiber.NewError(fiber.StatusBadRequest, "invalid due_after filter")
		}
		utc := parsed.UTC()
		filter.DueAfter = &utc
	}

	if filter.AssigneeID != nil && filter.Unassigned != nil && *filter.Unassigned {
		return ports.TodoFilter{}, 0, 0, fiber.NewError(fiber.StatusBadRequest, "cannot combine assignee_id with unassigned=true")
	}
	if filter.HasDueDate != nil && !*filter.HasDueDate && (filter.DueBefore != nil || filter.DueAfter != nil) {
		return ports.TodoFilter{}, 0, 0, fiber.NewError(fiber.StatusBadRequest, "cannot combine has_due_date=false with due_before or due_after")
	}
	if filter.DueAfter != nil && filter.DueBefore != nil && filter.DueAfter.After(*filter.DueBefore) {
		return ports.TodoFilter{}, 0, 0, fiber.NewError(fiber.StatusBadRequest, "due_after must not be after due_before")
	}

	return filter, page, pageSize, nil
}

func parseStrictBoolQuery(raw string) (bool, bool) {
	switch raw {
	case "true":
		return true, true
	case "false":
		return false, true
	default:
		return false, false
	}
}
