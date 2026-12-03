package handlers

import "github.com/gofiber/fiber/v3"

// RegisterRoutes mounts the reading list item endpoints on the router.
func RegisterRoutes(router fiber.Router, h *Handler) {
	router.Post("/reading-list-items", h.Create)
	router.Get("/reading-list-items", h.List)
	router.Get("/reading-list-items/:id", h.GetByID)
	router.Put("/reading-list-items/:id", h.Update)
	router.Delete("/reading-list-items/:id", h.Delete)
}
