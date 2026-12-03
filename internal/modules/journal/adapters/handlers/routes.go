package handlers

import "github.com/gofiber/fiber/v3"

// RegisterTenantRoutes mounts workspace-scoped journal routes under
// /workspaces/:workspaceID/journal-entries.
func RegisterTenantRoutes(router fiber.Router, h *Handler) {
	router.Get("/workspaces/:workspaceID/journal-entries", h.List)
	router.Post("/workspaces/:workspaceID/journal-entries", h.Create)
	router.Get("/workspaces/:workspaceID/journal-entries/:id", h.GetByID)
	router.Put("/workspaces/:workspaceID/journal-entries/:id", h.Update)
	router.Delete("/workspaces/:workspaceID/journal-entries/:id", h.Delete)
}
