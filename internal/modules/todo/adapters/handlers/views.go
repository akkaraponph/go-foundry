package handlers

import (
	"context"

	httputils "go-foundry/internal/adapters/http/utils"
	"go-foundry/internal/modules/todo/adapters/handlers/dto"
	"go-foundry/internal/modules/todo/ports"
	"go-foundry/internal/platform/httpresponse"

	"github.com/gofiber/fiber/v3"
)

func RegisterViewRoutes(r fiber.Router, s ports.ViewService) {
	const base = "/workspaces/:workspaceID/todo-views"
	r.Get(base, viewHandler(s, "list"))
	r.Post(base, viewHandler(s, "create"))
	r.Get(base+"/:viewID", viewHandler(s, "read"))
	r.Put(base+"/:viewID", viewHandler(s, "update"))
	r.Delete(base+"/:viewID", viewHandler(s, "delete"))
	r.Get(base+"/:viewID/todos", viewHandler(s, "execute"))
}

func viewHandler(s ports.ViewService, op string) fiber.Handler {
	return func(c fiber.Ctx) error {
		a, w, e := bindWorkspaceActor(c)
		if e != nil {
			return e
		}
		var id string
		if op != "create" && op != "list" {
			id, e = bindResourceID(c, "viewID", "invalid view id")
			if e != nil {
				return e
			}
		}
		ctx, cancel := context.WithTimeout(c.Context(), httputils.RequestTimeout)
		defer cancel()
		switch op {
		case "create", "update":
			var req dto.ViewRequest
			if e = httputils.DecodeStrictJSON(c, &req); e != nil {
				return e
			}
			if req.Filters == nil {
				return fiber.NewError(400, "filters object required")
			}
			v, e := s.SaveView(ctx, a, w, id, ports.View{Name: req.Name, Shared: bool(req.Shared), Filters: ports.TodoFilter(*req.Filters)})
			if e != nil {
				return e
			}
			if op == "create" {
				return httpresponse.Created(c, dto.ViewFrom(v), "view created")
			}
			return httpresponse.OK(c, dto.ViewFrom(v), "view updated")
		case "read":
			v, e := s.GetView(ctx, a, w, id)
			if e != nil {
				return e
			}
			return httpresponse.OK(c, dto.ViewFrom(v), "view retrieved")
		case "delete":
			if e = s.DeleteView(ctx, a, w, id); e != nil {
				return e
			}
			return httpresponse.NoContent(c)
		default:
			p, size, e := httputils.BindPagination(c)
			if e != nil {
				return e
			}
			if op == "execute" {
				page, e := s.ExecuteView(ctx, a, w, id, p, size)
				if e != nil {
					return e
				}
				return httpresponse.PageMappedWithCount(c, page.Items, dto.TodoFromDomain, "todos retrieved", p, size, page.Count)
			}
			page, e := s.ListViews(ctx, a, w, p, size)
			if e != nil {
				return e
			}
			return httpresponse.PageMappedWithCount(c, page.Items, dto.ViewFrom, "views retrieved", p, size, page.Count)
		}
	}
}
