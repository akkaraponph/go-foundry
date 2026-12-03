package handlers

import "github.com/gofiber/fiber/v3"

// RegisterRoutes mounts the journal entry endpoints on the router.
func RegisterRoutes(router fiber.Router, h *Handler) {
	router.Post("/journal-entries", h.Create)
	router.Get("/journal-entries", h.List)
	router.Get("/journal-entries/:id", h.GetByID)
	router.Put("/journal-entries/:id", h.Update)
	router.Delete("/journal-entries/:id", h.Delete)
}
