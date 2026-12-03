package handlers

import (
	"context"
	"mime"
	"net/mail"
	"strconv"
	"strings"
	"time"

	"github.com/gofiber/fiber/v3"
	"golang-hexagonal-base/internal/core/domain"
	"golang-hexagonal-base/internal/core/ports"
	"golang-hexagonal-base/internal/platform/httpresponse"
	"golang-hexagonal-base/internal/shared/pagination"
)

// UserHandler serves the user HTTP endpoints.
type UserHandler struct {
	users ports.UserService
}

// NewUserHandler constructs a handler for the user use cases.
func NewUserHandler(users ports.UserService) *UserHandler {
	return &UserHandler{users: users}
}

type createUserRequest struct {
	Name  string `json:"name"`
	Email string `json:"email"`
}

type userResponse struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	Email     string    `json:"email"`
	CreatedAt time.Time `json:"created_at"`
}

func responseFromUser(user domain.User) userResponse {
	return userResponse{ID: user.ID, Name: user.Name, Email: user.Email, CreatedAt: user.CreatedAt}
}

func (h *UserHandler) Create(c fiber.Ctx) error {
	mediaType, _, err := mime.ParseMediaType(c.Get(fiber.HeaderContentType))
	if err != nil || mediaType != fiber.MIMEApplicationJSON {
		return fiber.NewError(fiber.StatusUnsupportedMediaType, "application/json required")
	}
	var request createUserRequest
	if err := c.Bind().Body(&request); err != nil {
		return fiber.NewError(fiber.StatusBadRequest, "invalid JSON body")
	}
	request.Name = strings.TrimSpace(request.Name)
	request.Email = strings.TrimSpace(request.Email)
	address, err := mail.ParseAddress(request.Email)
	if len(request.Name) == 0 || len(request.Name) > 100 || len(request.Email) > 254 || err != nil || address.Address != request.Email {
		return fiber.NewError(fiber.StatusUnprocessableEntity, "invalid user name or email")
	}
	ctx, cancel := context.WithTimeout(c.Context(), 5*time.Second)
	defer cancel()
	user, err := h.users.Create(ctx, ports.CreateUserInput{
		Name: strings.Clone(request.Name), Email: strings.Clone(request.Email),
	}).Get()
	if err != nil {
		return err
	}
	return httpresponse.OK(c, responseFromUser(user), "user created")
}

func (h *UserHandler) GetByID(c fiber.Ctx) error {
	var request struct {
		ID string `uri:"id"`
	}
	if err := c.Bind().URI(&request); err != nil || strings.TrimSpace(request.ID) == "" {
		return fiber.NewError(fiber.StatusBadRequest, "invalid user id")
	}
	ctx, cancel := context.WithTimeout(c.Context(), 5*time.Second)
	defer cancel()
	user, err := h.users.GetByID(ctx, strings.Clone(request.ID)).Get()
	if err != nil {
		return err
	}
	return httpresponse.OK(c, responseFromUser(user), "user retrieved")
}

func (h *UserHandler) List(c fiber.Ctx) error {
	var request struct {
		Page     string `query:"page"`
		PageSize string `query:"page_size"`
	}
	if err := c.Bind().Query(&request); err != nil {
		return fiber.NewError(fiber.StatusBadRequest, "invalid pagination")
	}
	page, pageSize := 1, pagination.DefaultPageSize
	if request.Page != "" {
		var err error
		page, err = strconv.Atoi(request.Page)
		if err != nil || page < 1 {
			return fiber.NewError(fiber.StatusBadRequest, "invalid page")
		}
	}
	if request.PageSize != "" {
		var err error
		pageSize, err = strconv.Atoi(request.PageSize)
		if err != nil || pageSize < 1 || pageSize > pagination.MaxPageSize {
			return fiber.NewError(fiber.StatusBadRequest, "invalid page size")
		}
	}
	ctx, cancel := context.WithTimeout(c.Context(), 5*time.Second)
	defer cancel()
	users, err := h.users.List(ctx, page, pageSize).Get()
	if err != nil {
		return err
	}
	responses := make([]userResponse, 0, len(users))
	for _, user := range users {
		responses = append(responses, responseFromUser(user))
	}
	return httpresponse.Page(c, responses, "users retrieved", page, pageSize)
}
