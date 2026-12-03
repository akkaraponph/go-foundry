// Package handlers is the journal module's HTTP adapter.
package handlers

import (
	"context"
	"strings"

	"github.com/gofiber/fiber/v3"
	"golang-hexagonal-base/internal/adapters/http/tenanthttp"
	"golang-hexagonal-base/internal/modules/journal/adapters/handlers/dto"
	"golang-hexagonal-base/internal/modules/journal/ports"
	tenant "golang-hexagonal-base/internal/modules/tenant/domain"
	"golang-hexagonal-base/internal/platform/httpresponse"
)

const (
	maxTitleLength = 200
	maxBodyLength  = 10_000
)

// Handler serves workspace-scoped journal entry HTTP endpoints.
type Handler struct {
	auth    ports.Authorizer
	entries ports.TenantEntryService
}

// NewHandler constructs a workspace-scoped journal HTTP handler.
func NewHandler(auth ports.Authorizer, entries ports.TenantEntryService) *Handler {
	return &Handler{auth: auth, entries: entries}
}

func (h *Handler) Create(c fiber.Ctx) error {
	actor, wsID, err := actorAndWorkspace(c)
	if err != nil {
		return err
	}
	var req dto.EntryRequest
	if err := tenanthttp.DecodeStrictJSON(c, &req); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(c.Context(), tenanthttp.RequestTimeout)
	defer cancel()
	input, err := h.validateEntryInput(ctx, actor, wsID, req)
	if err != nil {
		return err
	}
	entry, err := h.entries.Create(ctx, actor, wsID, input).Get()
	if err != nil {
		return err
	}
	return httpresponse.Created(c, dto.EntryFromDomain(entry), "journal entry created")
}

func (h *Handler) GetByID(c fiber.Ctx) error {
	actor, wsID, err := actorAndWorkspace(c)
	if err != nil {
		return err
	}
	id, err := tenanthttp.BindPathParam(c, "id", "invalid journal entry id")
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(c.Context(), tenanthttp.RequestTimeout)
	defer cancel()
	entry, err := h.entries.GetByID(ctx, actor, wsID, id).Get()
	if err != nil {
		return err
	}
	return httpresponse.OK(c, dto.EntryFromDomain(entry), "journal entry retrieved")
}

func (h *Handler) List(c fiber.Ctx) error {
	actor, wsID, err := actorAndWorkspace(c)
	if err != nil {
		return err
	}
	page, pageSize, err := tenanthttp.BindPagination(c)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(c.Context(), tenanthttp.RequestTimeout)
	defer cancel()
	result, err := h.entries.List(ctx, actor, wsID, page, pageSize).Get()
	if err != nil {
		return err
	}
	return httpresponse.PageMappedWithCount(c, result.Items, dto.EntryFromDomain, "journal entries retrieved", page, pageSize, result.Count)
}

func (h *Handler) Update(c fiber.Ctx) error {
	actor, wsID, err := actorAndWorkspace(c)
	if err != nil {
		return err
	}
	id, err := tenanthttp.BindPathParam(c, "id", "invalid journal entry id")
	if err != nil {
		return err
	}
	var req dto.EntryRequest
	if err := tenanthttp.DecodeStrictJSON(c, &req); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(c.Context(), tenanthttp.RequestTimeout)
	defer cancel()
	input, err := h.validateEntryInput(ctx, actor, wsID, req)
	if err != nil {
		return err
	}
	entry, err := h.entries.Update(ctx, actor, wsID, id, input).Get()
	if err != nil {
		return err
	}
	return httpresponse.OK(c, dto.EntryFromDomain(entry), "journal entry updated")
}

func (h *Handler) Delete(c fiber.Ctx) error {
	actor, wsID, err := actorAndWorkspace(c)
	if err != nil {
		return err
	}
	id, err := tenanthttp.BindPathParam(c, "id", "invalid journal entry id")
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(c.Context(), tenanthttp.RequestTimeout)
	defer cancel()
	if _, err := h.entries.Delete(ctx, actor, wsID, id).Get(); err != nil {
		return err
	}
	return httpresponse.NoContent(c)
}

func actorAndWorkspace(c fiber.Ctx) (tenant.UserID, tenant.TenantID, error) {
	actor, err := tenanthttp.ActorFromCtx(c)
	if err != nil {
		return "", "", err
	}
	wsID, err := tenanthttp.BindPathParam(c, "workspaceID", "invalid workspace id")
	if err != nil {
		return "", "", err
	}
	return actor, tenant.TenantID(wsID), nil
}

// validateEntryInput validates a decoded body. It authorizes before reporting a
// validation failure so a caller without write access learns nothing about
// the payload rules. The returned strings are copies that outlive the handler.
func (h *Handler) validateEntryInput(
	ctx context.Context,
	actor tenant.UserID,
	wsID tenant.TenantID,
	req dto.EntryRequest,
) (ports.EntryInput, error) {
	var title, body string
	if req.Title != nil {
		title = strings.TrimSpace(*req.Title)
	}
	if req.Body != nil {
		body = strings.TrimSpace(*req.Body)
	}
	if req.Title == nil || req.Body == nil || title == "" || len(title) > maxTitleLength || body == "" || len(body) > maxBodyLength {
		if _, authErr := h.auth.Require(ctx, actor, wsID, tenant.PermissionResourcesWrite); authErr != nil {
			return ports.EntryInput{}, authErr
		}
		return ports.EntryInput{}, fiber.NewError(fiber.StatusUnprocessableEntity, "invalid journal entry title or body")
	}
	return ports.EntryInput{Title: strings.Clone(title), Body: strings.Clone(body)}, nil
}
