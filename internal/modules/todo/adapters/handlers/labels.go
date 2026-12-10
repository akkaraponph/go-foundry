package handlers

import (
	"context"

	httputils "go-foundry/internal/adapters/http/utils"
	coreports "go-foundry/internal/modules/core/ports"
	"go-foundry/internal/modules/todo/adapters/handlers/dto"
	"go-foundry/internal/modules/todo/domain"
	"go-foundry/internal/modules/todo/ports"
	"go-foundry/internal/platform/httpresponse"

	"github.com/gofiber/fiber/v3"
	"github.com/samber/mo"
)

type LabelHandler struct {
	auth   ports.Authorizer
	labels ports.TenantLabelService
}

func NewLabelHandler(auth ports.Authorizer, labels ports.TenantLabelService) *LabelHandler {
	return &LabelHandler{auth: auth, labels: labels}
}

func RegisterLabelRoutes(router fiber.Router, h *LabelHandler) {
	router.Post("/workspaces/:workspaceID/labels", h.CreateLabel)
	router.Get("/workspaces/:workspaceID/labels", h.ListLabels)
	router.Patch("/workspaces/:workspaceID/labels/:labelID", h.RenameLabel)
	router.Delete("/workspaces/:workspaceID/labels/:labelID", h.DeleteLabel)
	router.Put("/workspaces/:workspaceID/todos/:id/labels/:labelID", h.AttachTodoLabel)
	router.Delete("/workspaces/:workspaceID/todos/:id/labels/:labelID", h.RemoveTodoLabel)
}

func (h *LabelHandler) CreateLabel(c fiber.Ctx) error {
	actor, workspace, err := bindWorkspaceActor(c)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(c.Context(), httputils.RequestTimeout)
	defer cancel()
	name, err := h.bindLabelName(c, ctx, actor, workspace)
	if err != nil {
		return err
	}
	label, err := h.labels.CreateLabel(ctx, actor, workspace, name).Get()
	if err != nil {
		return err
	}
	return httpresponse.Created(c, dto.LabelFromDomain(label), "label created")
}

func (h *LabelHandler) ListLabels(c fiber.Ctx) error {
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
	result, err := h.labels.ListLabels(ctx, actor, workspace, page, size).Get()
	if err != nil {
		return err
	}
	return httpresponse.PageMappedWithCount(c, result.Items, dto.LabelFromDomain, "labels retrieved", page, size, result.Count)
}

func (h *LabelHandler) RenameLabel(c fiber.Ctx) error {
	actor, workspace, err := bindWorkspaceActor(c)
	if err != nil {
		return err
	}
	labelID, err := bindResourceID(c, "labelID", "invalid label id")
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(c.Context(), httputils.RequestTimeout)
	defer cancel()
	name, err := h.bindLabelName(c, ctx, actor, workspace)
	if err != nil {
		return err
	}
	label, err := h.labels.RenameLabel(ctx, actor, workspace, labelID, name).Get()
	if err != nil {
		return err
	}
	return httpresponse.OK(c, dto.LabelFromDomain(label), "label updated")
}

func (h *LabelHandler) DeleteLabel(c fiber.Ctx) error {
	actor, workspace, err := bindWorkspaceActor(c)
	if err != nil {
		return err
	}
	labelID, err := bindResourceID(c, "labelID", "invalid label id")
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(c.Context(), httputils.RequestTimeout)
	defer cancel()
	if _, err := h.labels.DeleteLabel(ctx, actor, workspace, labelID).Get(); err != nil {
		return err
	}
	return httpresponse.NoContent(c)
}

func (h *LabelHandler) AttachTodoLabel(c fiber.Ctx) error {
	return h.changeTodoLabel(c, h.labels.AttachTodoLabel)
}

func (h *LabelHandler) RemoveTodoLabel(c fiber.Ctx) error {
	return h.changeTodoLabel(c, h.labels.RemoveTodoLabel)
}

func (h *LabelHandler) changeTodoLabel(c fiber.Ctx, change func(context.Context, coreports.UserID, coreports.TenantID, string, string) mo.Result[struct{}]) error {
	actor, workspace, err := bindWorkspaceActor(c)
	if err != nil {
		return err
	}
	todoID, err := bindResourceID(c, "id", "invalid todo id")
	if err != nil {
		return err
	}
	labelID, err := bindResourceID(c, "labelID", "invalid label id")
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(c.Context(), httputils.RequestTimeout)
	defer cancel()
	if _, err := change(ctx, actor, workspace, todoID, labelID).Get(); err != nil {
		return err
	}
	return httpresponse.NoContent(c)
}

func (h *LabelHandler) bindLabelName(c fiber.Ctx, ctx context.Context, actor coreports.UserID, workspace coreports.TenantID) (string, error) {
	var req dto.LabelRequest
	if err := httputils.DecodeStrictJSON(c, &req); err != nil {
		return "", err
	}
	name, err := domain.NormalizeLabelName(req.Name)
	if err != nil {
		return "", resourceValidationError(ctx, h.auth, actor, workspace, err.Error())
	}
	return name, nil
}
