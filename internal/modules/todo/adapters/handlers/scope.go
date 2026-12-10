package handlers

import (
	"context"
	"net/url"
	"strings"

	middlewares "go-foundry/internal/adapters/http/middlewares"
	coreports "go-foundry/internal/modules/core/ports"
	"go-foundry/internal/modules/todo/domain"

	"github.com/gofiber/fiber/v3"
)

func bindWorkspaceActor(c fiber.Ctx) (coreports.UserID, coreports.TenantID, error) {
	actor, err := middlewares.ActorFromCtx(c)
	if err != nil {
		return "", "", err
	}
	workspace, err := bindResourceID(c, "workspaceID", "invalid workspace id")
	return actor, coreports.TenantID(workspace), err
}

func bindResourceID(c fiber.Ctx, param, message string) (string, error) {
	id := c.Params(param)
	if !c.App().Config().UnescapePath {
		decoded, err := url.PathUnescape(id)
		if err != nil {
			return "", fiber.NewError(fiber.StatusBadRequest, message)
		}
		id = decoded
	}
	id, valid := domain.NormalizeResourceID(id)
	if !valid {
		return "", fiber.NewError(fiber.StatusBadRequest, message)
	}
	return strings.Clone(id), nil
}

// Preserve workspace concealment when a structurally valid body fails a
// business validation check in the handler.
func resourceValidationError(ctx context.Context, auth coreports.WorkspaceAuthorizer, actor coreports.UserID, workspace coreports.TenantID, message string) error {
	if _, err := auth.Require(ctx, actor, workspace, coreports.PermissionResourcesWrite); err != nil {
		return err
	}
	return fiber.NewError(fiber.StatusUnprocessableEntity, message)
}
