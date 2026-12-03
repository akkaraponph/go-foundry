package handlers

import (
	"context"
	"golang-hexagonal-base/internal/modules/reading_list/adapters/handlers/dto"
	"strings"

	"github.com/gofiber/fiber/v3"
	"golang-hexagonal-base/internal/adapters/http/tenanthttp"
	"golang-hexagonal-base/internal/modules/reading_list/ports"
	tenant "golang-hexagonal-base/internal/modules/tenant/domain"
	"golang-hexagonal-base/internal/platform/httpresponse"
)

const (
	maxTitleLength = 200
	maxURLLength   = 2048
)

// TenantHandler serves workspace-scoped reading list HTTP endpoints.
type TenantHandler struct {
	auth  ports.Authorizer
	items ports.TenantItemService
}

// NewTenantHandler constructs a workspace-scoped reading list HTTP handler.
func NewTenantHandler(auth ports.Authorizer, items ports.TenantItemService) *TenantHandler {
	return &TenantHandler{auth: auth, items: items}
}

// RegisterTenantRoutes mounts workspace-scoped reading list routes under /workspaces/:workspaceID/reading-list/items.
func RegisterTenantRoutes(router fiber.Router, h *TenantHandler) {
	router.Get("/workspaces/:workspaceID/reading-list/items", h.List)
	router.Post("/workspaces/:workspaceID/reading-list/items", h.Create)
	router.Get("/workspaces/:workspaceID/reading-list/items/:id", h.GetByID)
	router.Put("/workspaces/:workspaceID/reading-list/items/:id", h.Update)
	router.Delete("/workspaces/:workspaceID/reading-list/items/:id", h.Delete)
}

func (h *TenantHandler) Create(c fiber.Ctx) error {
	actor, err := tenanthttp.ActorFromCtx(c)
	if err != nil {
		return err
	}
	wsID, err := tenanthttp.BindPathParam(c, "workspaceID", "invalid workspace id")
	if err != nil {
		return err
	}
	var req dto.TenantItemRequest
	if err := tenanthttp.DecodeStrictJSON(c, &req); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(c.Context(), tenanthttp.RequestTimeout)
	defer cancel()
	input, err := h.validateTenantItemInput(ctx, actor, tenant.TenantID(wsID), req)
	if err != nil {
		return err
	}
	item, err := h.items.Create(ctx, actor, tenant.TenantID(wsID), input).Get()
	if err != nil {
		return err
	}
	return httpresponse.Created(c, dto.ItemFromDomain(item), "reading list item created")
}

func (h *TenantHandler) GetByID(c fiber.Ctx) error {
	actor, err := tenanthttp.ActorFromCtx(c)
	if err != nil {
		return err
	}
	wsID, err := tenanthttp.BindPathParam(c, "workspaceID", "invalid workspace id")
	if err != nil {
		return err
	}
	id, err := tenanthttp.BindPathParam(c, "id", "invalid reading list item id")
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(c.Context(), tenanthttp.RequestTimeout)
	defer cancel()
	item, err := h.items.GetByID(ctx, actor, tenant.TenantID(wsID), id).Get()
	if err != nil {
		return err
	}
	return httpresponse.OK(c, dto.ItemFromDomain(item), "reading list item retrieved")
}

func (h *TenantHandler) List(c fiber.Ctx) error {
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
	result, err := h.items.List(ctx, actor, tenant.TenantID(wsID), page, pageSize).Get()
	if err != nil {
		return err
	}
	return httpresponse.PageMappedWithCount(c, result.Items, dto.ItemFromDomain, "reading list items retrieved", page, pageSize, result.Count)
}

func (h *TenantHandler) Update(c fiber.Ctx) error {
	actor, err := tenanthttp.ActorFromCtx(c)
	if err != nil {
		return err
	}
	wsID, err := tenanthttp.BindPathParam(c, "workspaceID", "invalid workspace id")
	if err != nil {
		return err
	}
	id, err := tenanthttp.BindPathParam(c, "id", "invalid reading list item id")
	if err != nil {
		return err
	}
	var req dto.TenantItemRequest
	if err := tenanthttp.DecodeStrictJSON(c, &req); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(c.Context(), tenanthttp.RequestTimeout)
	defer cancel()
	input, err := h.validateTenantItemInput(ctx, actor, tenant.TenantID(wsID), req)
	if err != nil {
		return err
	}
	item, err := h.items.Update(ctx, actor, tenant.TenantID(wsID), id, input).Get()
	if err != nil {
		return err
	}
	return httpresponse.OK(c, dto.ItemFromDomain(item), "reading list item updated")
}

func (h *TenantHandler) Delete(c fiber.Ctx) error {
	actor, err := tenanthttp.ActorFromCtx(c)
	if err != nil {
		return err
	}
	wsID, err := tenanthttp.BindPathParam(c, "workspaceID", "invalid workspace id")
	if err != nil {
		return err
	}
	id, err := tenanthttp.BindPathParam(c, "id", "invalid reading list item id")
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(c.Context(), tenanthttp.RequestTimeout)
	defer cancel()
	if _, err := h.items.Delete(ctx, actor, tenant.TenantID(wsID), id).Get(); err != nil {
		return err
	}
	return httpresponse.NoContent(c)
}

func (h *TenantHandler) validateTenantItemInput(
	ctx context.Context,
	actor tenant.UserID,
	wsID tenant.TenantID,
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
		if _, authErr := h.auth.Require(ctx, actor, wsID, tenant.PermissionResourcesWrite); authErr != nil {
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
