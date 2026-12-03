package handlers

import "github.com/gofiber/fiber/v3"

// RegisterRoutes mounts the workspace and membership endpoints on the router.
func RegisterRoutes(router fiber.Router, h *HandlerDependencies) {
	router.Post("/workspaces", h.CreateWorkspace)
	router.Get("/workspaces", h.ListWorkspaces)
	router.Get("/workspaces/:workspaceID/members", h.ListMembers)
	router.Post("/workspaces/:workspaceID/members", h.AddMember)
	router.Patch("/workspaces/:workspaceID/members/:userID", h.ChangeMemberRole)
	router.Delete("/workspaces/:workspaceID/members/:userID", h.RemoveMember)
	router.Post("/workspaces/:workspaceID/ownership-transfers", h.TransferOwnership)
}
