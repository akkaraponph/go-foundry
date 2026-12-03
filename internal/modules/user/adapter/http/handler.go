package httpadapter

import (
	"github.com/gofiber/fiber/v3"
	"golang-hexagonal-base/internal/adapters/http/handlers"
	"golang-hexagonal-base/internal/adapters/http/routes"
	"golang-hexagonal-base/internal/modules/user/application"
)

type Handler struct {
	users *handlers.UserHandler
}

func NewHandler(users application.UserService) *Handler {
	return &Handler{users: handlers.NewUserHandler(users)}
}

func (h *Handler) Register(router fiber.Router) {
	routes.RegisterUserRoutes(router, h.users)
}
