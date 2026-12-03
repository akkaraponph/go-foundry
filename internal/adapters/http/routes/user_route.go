package routes

import (
	"github.com/gofiber/fiber/v3"
	"golang-hexagonal-base/internal/adapters/http/handlers"
)

// RegisterUserRoutes mounts the user endpoints on the router.
func RegisterUserRoutes(router fiber.Router, users *handlers.UserHandler) {
	router.Post("/users", users.Create)
	router.Get("/users", users.List)
	router.Get("/users/:id", users.GetByID)
}
