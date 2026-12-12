package handlers

import (
	"context"

	"go-foundry/internal/adapters/http/middlewares"
	httputils "go-foundry/internal/adapters/http/utils"
	"go-foundry/internal/modules/tenant/adapters/handlers/dto"
	"go-foundry/internal/modules/tenant/ports"
	"go-foundry/internal/platform/httpresponse"

	"github.com/gofiber/fiber/v3"
)

func RegisterInbox(r fiber.Router, guard fiber.Handler, s ports.InboxService) {
	const base = "/workspaces/:workspaceID/invitations"
	r.Post(base, inboxHandler(s, "create"))
	r.Get(base, inboxHandler(s, "workspace"))
	for path, status := range map[string]string{"accept": "accepted", "decline": "declined", "revoke": "revoked"} {
		r.Post(base+"/:invitationID/"+path, inboxHandler(s, status))
	}
	r.Get("/invitations", guard, inboxHandler(s, "pending"))
	r.Get("/notifications", guard, inboxHandler(s, "notifications"))
	r.Patch("/notifications/:notificationID/read", guard, inboxHandler(s, "read"))
	r.Post("/notifications/read-all", guard, inboxHandler(s, "read-all"))
}

func inboxHandler(s ports.InboxService, action string) fiber.Handler {
	return func(c fiber.Ctx) error {
		a, e := middlewares.ActorFromCtx(c)
		if e != nil {
			return e
		}
		ctx, cancel := context.WithTimeout(c.Context(), httputils.RequestTimeout)
		defer cancel()
		var w ports.TenantID
		if action != "pending" && action != "read" && action != "read-all" && action != "notifications" {
			raw, err := httputils.BindPathParam(c, "workspaceID", "invalid workspace id")
			if err != nil {
				return err
			}
			w = ports.TenantID(raw)
		}
		switch action {
		case "create":
			var req dto.Invite
			if e = httputils.DecodeStrictJSON(c, &req); e != nil {
				return e
			}
			i, e := s.Invite(ctx, a, w, req.Email, req.Role)
			if e != nil {
				return e
			}
			return httpresponse.Created(c, dto.InvitationResponse(i), "invitation created")
		case "workspace", "pending":
			p, size, e := httputils.BindPagination(c)
			if e != nil {
				return e
			}
			page, e := s.ListInvitations(ctx, a, w, p, size)
			if e != nil {
				return e
			}
			return httpresponse.PageMappedWithCount(c, page.Items, dto.InvitationResponse, "invitations retrieved", p, size, page.Count)
		case "read", "read-all":
			var id string
			if action == "read" {
				id, e = httputils.BindPathParam(c, "notificationID", "invalid notification id")
				if e != nil {
					return e
				}
			}
			if e = s.MarkRead(ctx, a, id); e != nil {
				return e
			}
			return httpresponse.NoContent(c)
		case "notifications":
			p, size, e := httputils.BindPaginationWithFilter(c, "read")
			if e != nil {
				return e
			}
			var read *bool
			if raw, ok := c.Queries()["read"]; ok {
				if (raw != "true" && raw != "false") || len(c.Request().URI().QueryArgs().PeekMulti("read")) != 1 {
					return fiber.NewError(400, "invalid read filter")
				}
				v := raw == "true"
				read = &v
			}
			page, e := s.ListNotifications(ctx, a, read, p, size)
			if e != nil {
				return e
			}
			return httpresponse.PageMappedWithCount(c, page.Items, dto.NotificationResponse, "notifications retrieved", p, size, page.Count)
		default:
			id, e := httputils.BindPathParam(c, "invitationID", "invalid invitation id")
			if e != nil {
				return e
			}
			i, e := s.ResolveInvitation(ctx, a, w, id, action)
			if e != nil {
				return e
			}
			return httpresponse.OK(c, dto.InvitationResponse(i), "invitation "+action)
		}
	}
}
