package handlers

import (
	"context"
	"strings"

	"github.com/gofiber/fiber/v3"
	"golang-hexagonal-base/internal/adapters/http/tenanthttp"
	"golang-hexagonal-base/internal/modules/tenant/adapters/handlers/dto"
	domain "golang-hexagonal-base/internal/modules/tenant/domain"
	"golang-hexagonal-base/internal/modules/tenant/ports"
	"golang-hexagonal-base/internal/platform/httpresponse"
)

// Handler serves workspace creation, discovery, and membership HTTP endpoints.
type HandlerDependencies struct {
	workspaces ports.WorkspaceService
}

// NewHandler constructs a workspace HTTP handler.
func NewHandler(workspaces ports.WorkspaceService) *HandlerDependencies {
	return &HandlerDependencies{workspaces: workspaces}
}

func (h *HandlerDependencies) CreateWorkspace(c fiber.Ctx) error {
	actor, err := tenanthttp.ActorFromCtx(c)
	if err != nil {
		return err
	}
	var req dto.CreateWorkspaceRequest
	if err := tenanthttp.DecodeStrictJSON(c, &req); err != nil {
		return err
	}
	if req.Name == nil {
		return domain.ErrInvalidWorkspaceName
	}
	ctx, cancel := context.WithTimeout(c.Context(), tenanthttp.RequestTimeout)
	defer cancel()
	created, err := h.workspaces.CreateWorkspace(ctx, actor, strings.Clone(*req.Name)).Get()
	if err != nil {
		return err
	}
	return httpresponse.Created(c, dto.WorkspaceFromDomain(created), "workspace created")
}

func (h *HandlerDependencies) ListWorkspaces(c fiber.Ctx) error {
	actor, err := tenanthttp.ActorFromCtx(c)
	if err != nil {
		return err
	}
	page, pageSize, err := tenanthttp.BindPagination(c)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(c.Context(), tenanthttp.RequestTimeout)
	defer cancel()
	result, err := h.workspaces.ListWorkspaces(ctx, actor, page, pageSize).Get()
	if err != nil {
		return err
	}
	return httpresponse.PageMappedWithCount(c, result.Items, dto.WorkspaceFromDomain, "workspaces retrieved", page, pageSize, result.Count)
}

func (h *HandlerDependencies) ListMembers(c fiber.Ctx) error {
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
	result, err := h.workspaces.ListMembers(ctx, actor, domain.TenantID(wsID), page, pageSize).Get()
	if err != nil {
		return err
	}
	return httpresponse.PageMappedWithCount(c, result.Items, dto.MemberFromDomain, "workspace members retrieved", page, pageSize, result.Count)
}

func (h *HandlerDependencies) AddMember(c fiber.Ctx) error {
	actor, err := tenanthttp.ActorFromCtx(c)
	if err != nil {
		return err
	}
	wsID, err := tenanthttp.BindPathParam(c, "workspaceID", "invalid workspace id")
	if err != nil {
		return err
	}
	var req dto.AddMemberRequest
	if err := tenanthttp.DecodeStrictJSON(c, &req); err != nil {
		return err
	}
	var targetUserID, role string
	if req.UserID != nil {
		targetUserID = strings.Clone(*req.UserID)
	}
	if req.Role != nil {
		role = strings.Clone(*req.Role)
	}
	ctx, cancel := context.WithTimeout(c.Context(), tenanthttp.RequestTimeout)
	defer cancel()
	// Service checks caller workspace/membership authorization first before
	// reporting invalid domain fields, so non-members always receive concealed 404.
	if req.UserID == nil || req.Role == nil {
		if _, authErr := h.workspaces.Require(ctx, actor, domain.TenantID(wsID), domain.PermissionMembersAdd); authErr != nil {
			return authErr
		}
		if req.UserID == nil {
			return domain.ErrInvalidUserID
		}
		return domain.ErrInvalidRole
	}
	member, err := h.workspaces.AddMember(ctx, actor, domain.TenantID(wsID), ports.AddMemberInput{
		TargetUserID: domain.UserID(targetUserID),
		Role:         role,
	}).Get()
	if err != nil {
		return err
	}
	return httpresponse.Created(c, dto.MemberFromDomain(member), "workspace member added")
}

func (h *HandlerDependencies) ChangeMemberRole(c fiber.Ctx) error {
	actor, err := tenanthttp.ActorFromCtx(c)
	if err != nil {
		return err
	}
	wsID, err := tenanthttp.BindPathParam(c, "workspaceID", "invalid workspace id")
	if err != nil {
		return err
	}
	targetUserID, err := tenanthttp.BindPathParam(c, "userID", "invalid user id")
	if err != nil {
		return err
	}
	var req dto.ChangeRoleRequest
	if err := tenanthttp.DecodeStrictJSON(c, &req); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(c.Context(), tenanthttp.RequestTimeout)
	defer cancel()
	if req.Role == nil {
		if _, authErr := h.workspaces.Require(ctx, actor, domain.TenantID(wsID), domain.PermissionMembersChangeRole); authErr != nil {
			return authErr
		}
		return domain.ErrInvalidRole
	}
	updated, err := h.workspaces.ChangeMemberRole(
		ctx,
		actor,
		domain.TenantID(wsID),
		domain.UserID(targetUserID),
		strings.Clone(*req.Role),
	).Get()
	if err != nil {
		return err
	}
	return httpresponse.OK(c, dto.MemberFromDomain(updated), "workspace member role updated")
}

func (h *HandlerDependencies) RemoveMember(c fiber.Ctx) error {
	actor, err := tenanthttp.ActorFromCtx(c)
	if err != nil {
		return err
	}
	wsID, err := tenanthttp.BindPathParam(c, "workspaceID", "invalid workspace id")
	if err != nil {
		return err
	}
	targetUserID, err := tenanthttp.BindPathParam(c, "userID", "invalid user id")
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(c.Context(), tenanthttp.RequestTimeout)
	defer cancel()
	if _, err := h.workspaces.RemoveMember(ctx, actor, domain.TenantID(wsID), domain.UserID(targetUserID)).Get(); err != nil {
		return err
	}
	return httpresponse.NoContent(c)
}

func (h *HandlerDependencies) TransferOwnership(c fiber.Ctx) error {
	actor, err := tenanthttp.ActorFromCtx(c)
	if err != nil {
		return err
	}
	wsID, err := tenanthttp.BindPathParam(c, "workspaceID", "invalid workspace id")
	if err != nil {
		return err
	}
	var req dto.TransferOwnershipRequest
	if err := tenanthttp.DecodeStrictJSON(c, &req); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(c.Context(), tenanthttp.RequestTimeout)
	defer cancel()
	if req.UserID == nil {
		if _, authErr := h.workspaces.Require(ctx, actor, domain.TenantID(wsID), domain.PermissionOwnershipTransfer); authErr != nil {
			return authErr
		}
		return domain.ErrInvalidUserID
	}
	xfer, err := h.workspaces.TransferOwnership(
		ctx,
		actor,
		domain.TenantID(wsID),
		domain.UserID(strings.Clone(*req.UserID)),
	).Get()
	if err != nil {
		return err
	}
	return httpresponse.OK(c, dto.OwnershipTransferResponse{
		WorkspaceID:       string(xfer.TenantID),
		OwnerUserID:       string(xfer.NewOwnerID),
		PreviousOwnerID:   string(xfer.PreviousOwnerID),
		PreviousOwnerRole: string(xfer.PreviousOwnerRole),
	}, "workspace ownership transferred")
}
