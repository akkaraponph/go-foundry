package handlers

import (
	"context"
	"go-foundry/internal/modules/reading_list/adapters/handlers/dto"
	"strings"

	middlewares "go-foundry/internal/adapters/http/middlewares"
	httputils "go-foundry/internal/adapters/http/utils"
	coreports "go-foundry/internal/modules/core/ports"
	"go-foundry/internal/modules/reading_list/ports"
	"go-foundry/internal/platform/httpresponse"

	"github.com/gofiber/fiber/v3"
)

const (
	maxTitleLength = 200
	maxURLLength   = 2048
)

// ReadingListHandler serves workspace-scoped reading list HTTP endpoints.
type ReadingListHandler struct {
	auth  ports.Authorizer
	items ports.TenantItemService
}

// NewReadingListHandler constructs a workspace-scoped reading list HTTP handler.
func NewReadingListHandler(auth ports.Authorizer, items ports.TenantItemService) *ReadingListHandler {
	return &ReadingListHandler{auth: auth, items: items}
}

// RegisterTenantRoutes mounts workspace-scoped reading list routes under /workspaces/:workspaceID/reading-list/items.
func RegisterTenantRoutes(router fiber.Router, h *ReadingListHandler) {
	router.Get("/workspaces/:workspaceID/reading-list/items", h.List)
	router.Post("/workspaces/:workspaceID/reading-list/items", h.Create)
	router.Get("/workspaces/:workspaceID/reading-list/items/:id", h.GetByID)
	router.Put("/workspaces/:workspaceID/reading-list/items/:id", h.Update)
	router.Delete("/workspaces/:workspaceID/reading-list/items/:id", h.Delete)
}

func (h *ReadingListHandler) Create(c fiber.Ctx) error {
	actor, err := middlewares.ActorFromCtx(c)
	if err != nil {
		return err
	}
	wsID, err := httputils.BindPathParam(c, "workspaceID", "invalid workspace id")
	if err != nil {
		return err
	}
	var req dto.TenantItemRequest
	if err := httputils.DecodeStrictJSON(c, &req); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(c.Context(), httputils.RequestTimeout)
	defer cancel()
	input, err := h.validateTenantItemInput(ctx, actor, coreports.TenantID(wsID), req)
	if err != nil {
		return err
	}
	item, err := h.items.Create(ctx, actor, coreports.TenantID(wsID), input).Get()
	if err != nil {
		return err
	}
	return httpresponse.Created(c, dto.ItemFromDomain(item), "reading list item created")
}

func (h *ReadingListHandler) GetByID(c fiber.Ctx) error {
	actor, err := middlewares.ActorFromCtx(c)
	if err != nil {
		return err
	}
	wsID, err := httputils.BindPathParam(c, "workspaceID", "invalid workspace id")
	if err != nil {
		return err
	}
	id, err := httputils.BindPathParam(c, "id", "invalid reading list item id")
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(c.Context(), httputils.RequestTimeout)
	defer cancel()
	item, err := h.items.GetByID(ctx, actor, coreports.TenantID(wsID), id).Get()
	if err != nil {
		return err
	}
	return httpresponse.OK(c, dto.ItemFromDomain(item), "reading list item retrieved")
}

func (h *ReadingListHandler) List(c fiber.Ctx) error {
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
	result, err := h.items.List(ctx, actor, coreports.TenantID(wsID), page, pageSize).Get()
	if err != nil {
		return err
	}
	return httpresponse.PageMappedWithCount(c, result.Items, dto.ItemFromDomain, "reading list items retrieved", page, pageSize, result.Count)
}

func (h *ReadingListHandler) Update(c fiber.Ctx) error {
	actor, err := middlewares.ActorFromCtx(c)
	if err != nil {
		return err
	}
	wsID, err := httputils.BindPathParam(c, "workspaceID", "invalid workspace id")
	if err != nil {
		return err
	}
	id, err := httputils.BindPathParam(c, "id", "invalid reading list item id")
	if err != nil {
		return err
	}
	var req dto.TenantItemRequest
	if err := httputils.DecodeStrictJSON(c, &req); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(c.Context(), httputils.RequestTimeout)
	defer cancel()
	input, err := h.validateTenantItemInput(ctx, actor, coreports.TenantID(wsID), req)
	if err != nil {
		return err
	}
	item, err := h.items.Update(ctx, actor, coreports.TenantID(wsID), id, input).Get()
	if err != nil {
		return err
	}
	return httpresponse.OK(c, dto.ItemFromDomain(item), "reading list item updated")
}

func (h *ReadingListHandler) Delete(c fiber.Ctx) error {
	actor, err := middlewares.ActorFromCtx(c)
	if err != nil {
		return err
	}
	wsID, err := httputils.BindPathParam(c, "workspaceID", "invalid workspace id")
	if err != nil {
		return err
	}
	id, err := httputils.BindPathParam(c, "id", "invalid reading list item id")
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(c.Context(), httputils.RequestTimeout)
	defer cancel()
	if _, err := h.items.Delete(ctx, actor, coreports.TenantID(wsID), id).Get(); err != nil {
		return err
	}
	return httpresponse.NoContent(c)
}

func (h *ReadingListHandler) validateTenantItemInput(
	ctx context.Context,
	actor coreports.UserID,
	wsID coreports.TenantID,
	req dto.TenantItemRequest,
) (ports.ItemInput, error) {
	var title, link string
	if req.Title != nil {
		title = strings.TrimSpace(*req.Title)
	}
	if req.URL != nil {
		link = strings.TrimSpace(*req.URL)
	}
	if req.Title == nil || req.URL == nil || title == "" || len(title) > maxTitleLength || link == "" || len(link) > maxURLLength {
		if _, authErr := h.auth.Require(ctx, actor, wsID, coreports.PermissionResourcesWrite); authErr != nil {
			return ports.ItemInput{}, authErr
		}
		return ports.ItemInput{}, fiber.NewError(fiber.StatusUnprocessableEntity, "invalid reading list item title or url")
	}
	return ports.ItemInput{
		Title: strings.Clone(title),
		URL:   strings.Clone(link),
		Read:  bool(req.Read),
	}, nil
}
