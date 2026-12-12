package handlers

import (
	"context"

	httputils "go-foundry/internal/adapters/http/utils"
	"go-foundry/internal/modules/todo/adapters/handlers/dto"
	"go-foundry/internal/modules/todo/ports"
	"go-foundry/internal/platform/httpresponse"

	"github.com/gofiber/fiber/v3"
)

func RegisterActivityRoutes(r fiber.Router, s ports.ActivityService) {
	const base = "/workspaces/:workspaceID/todos/:id"
	r.Post(base+"/comments", func(c fiber.Ctx) error {
		a, w, e := bindWorkspaceActor(c)
		if e != nil {
			return e
		}
		id, e := bindResourceID(c, "id", "invalid todo id")
		if e != nil {
			return e
		}
		var req dto.Comment
		if e = httputils.DecodeStrictJSON(c, &req); e != nil {
			return e
		}
		ctx, cancel := context.WithTimeout(c.Context(), httputils.RequestTimeout)
		defer cancel()
		event, e := s.Comment(ctx, a, w, id, req.Body)
		if e != nil {
			return e
		}
		return httpresponse.Created(c, dto.ActivityFrom(event), "comment created")
	})
	r.Get(base+"/activity", func(c fiber.Ctx) error {
		a, w, e := bindWorkspaceActor(c)
		if e != nil {
			return e
		}
		id, e := bindResourceID(c, "id", "invalid todo id")
		if e != nil {
			return e
		}
		p, size, e := httputils.BindPagination(c)
		if e != nil {
			return e
		}
		ctx, cancel := context.WithTimeout(c.Context(), httputils.RequestTimeout)
		defer cancel()
		page, e := s.ListActivity(ctx, a, w, id, p, size)
		if e != nil {
			return e
		}
		return httpresponse.PageMappedWithCount(c, page.Items, dto.ActivityFrom, "activity retrieved", p, size, page.Count)
	})
}
