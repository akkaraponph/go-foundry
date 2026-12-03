// Package handlers is the reading list module's HTTP adapter.
package handlers

import (
	"context"
	"errors"
	"golang-hexagonal-base/internal/modules/reading_list/adapters/handlers/dto"
	"mime"
	"strconv"
	"strings"
	"time"

	"github.com/gofiber/fiber/v3"
	"golang-hexagonal-base/internal/modules/reading_list/domain"
	"golang-hexagonal-base/internal/modules/reading_list/ports"
	"golang-hexagonal-base/internal/platform/httpresponse"
	"golang-hexagonal-base/internal/shared/pagination"
)

const (
	requestTimeout = 5 * time.Second
	maxTitleLength = 200
	maxURLLength   = 2048
)

// Handler serves the reading list item HTTP endpoints.
type Handler struct {
	items ports.ItemService
}

// NewHandler constructs a handler for the reading list item use cases.
func NewHandler(items ports.ItemService) *Handler {
	return &Handler{items: items}
}

func (h *Handler) Create(c fiber.Ctx) error {
	input, err := bindItemInput(c)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(c.Context(), requestTimeout)
	defer cancel()
	item, err := h.items.CreateReadingListItem(ctx, input).Get()
	if err != nil {
		return mapError(err)
	}
	return httpresponse.OK(c, dto.ItemFromDomain(item), "reading list item created")
}

func (h *Handler) GetByID(c fiber.Ctx) error {
	id, err := bindID(c)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(c.Context(), requestTimeout)
	defer cancel()
	item, err := h.items.GetReadingListItemByID(ctx, id).Get()
	if err != nil {
		return mapError(err)
	}
	return httpresponse.OK(c, dto.ItemFromDomain(item), "reading list item retrieved")
}

func (h *Handler) List(c fiber.Ctx) error {
	page, pageSize, err := bindPage(c)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(c.Context(), requestTimeout)
	defer cancel()
	items, err := h.items.ListReadingListItems(ctx, page, pageSize).Get()
	if err != nil {
		return mapError(err)
	}
	return httpresponse.PageMapped(c, items, dto.ItemFromDomain, "reading list items retrieved", page, pageSize)
}

func (h *Handler) Update(c fiber.Ctx) error {
	id, err := bindID(c)
	if err != nil {
		return err
	}
	input, err := bindItemInput(c)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(c.Context(), requestTimeout)
	defer cancel()
	item, err := h.items.UpdateReadingListItem(ctx, id, input).Get()
	if err != nil {
		return mapError(err)
	}
	return httpresponse.OK(c, dto.ItemFromDomain(item), "reading list item updated")
}

func (h *Handler) Delete(c fiber.Ctx) error {
	id, err := bindID(c)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(c.Context(), requestTimeout)
	defer cancel()
	if _, err := h.items.DeleteReadingListItem(ctx, id).Get(); err != nil {
		return mapError(err)
	}
	return httpresponse.OK[any](c, nil, "reading list item deleted")
}

// bindItemInput reads and validates a JSON item body. The returned strings
// are copies, so they stay valid after the handler returns. URL syntax rules
// (scheme, host, no credentials) are enforced by the domain.
func bindItemInput(c fiber.Ctx) (ports.ItemInput, error) {
	mediaType, _, err := mime.ParseMediaType(c.Get(fiber.HeaderContentType))
	if err != nil || mediaType != fiber.MIMEApplicationJSON {
		return ports.ItemInput{}, fiber.NewError(fiber.StatusUnsupportedMediaType, "application/json required")
	}
	var request dto.ItemRequest
	if err := c.Bind().Body(&request); err != nil {
		return ports.ItemInput{}, fiber.NewError(fiber.StatusBadRequest, "invalid JSON body")
	}
	title := strings.TrimSpace(request.Title)
	link := strings.TrimSpace(request.URL)
	if title == "" || len(title) > maxTitleLength || link == "" || len(link) > maxURLLength {
		return ports.ItemInput{}, fiber.NewError(fiber.StatusUnprocessableEntity, "invalid reading list item title or url")
	}
	return ports.ItemInput{Title: strings.Clone(title), URL: strings.Clone(link), Read: request.Read}, nil
}

func bindID(c fiber.Ctx) (string, error) {
	var request struct {
		ID string `uri:"id"`
	}
	if err := c.Bind().URI(&request); err != nil || strings.TrimSpace(request.ID) == "" {
		return "", fiber.NewError(fiber.StatusBadRequest, "invalid reading list item id")
	}
	return strings.Clone(strings.TrimSpace(request.ID)), nil
}

func bindPage(c fiber.Ctx) (page, pageSize int, err error) {
	var request struct {
		Page     string `query:"page"`
		PageSize string `query:"page_size"`
	}
	if err := c.Bind().Query(&request); err != nil {
		return 0, 0, fiber.NewError(fiber.StatusBadRequest, "invalid pagination")
	}
	page, pageSize = 1, pagination.DefaultPageSize
	if request.Page != "" {
		if page, err = strconv.Atoi(request.Page); err != nil || page < 1 {
			return 0, 0, fiber.NewError(fiber.StatusBadRequest, "invalid page")
		}
	}
	if request.PageSize != "" {
		if pageSize, err = strconv.Atoi(request.PageSize); err != nil || pageSize < 1 || pageSize > pagination.MaxPageSize {
			return 0, 0, fiber.NewError(fiber.StatusBadRequest, "invalid page size")
		}
	}
	return page, pageSize, nil
}

// mapError turns the reading list module's errors into client-safe HTTP
// errors. Anything else is returned unchanged; the app's error handler logs it
// and answers 500 without details.
func mapError(err error) error {
	switch {
	case errors.Is(err, domain.ErrItemNotFound):
		return fiber.NewError(fiber.StatusNotFound, "reading list item not found")
	case errors.Is(err, domain.ErrInvalidItemID):
		return fiber.NewError(fiber.StatusBadRequest, "invalid reading list item id")
	case errors.Is(err, domain.ErrInvalidItem):
		return fiber.NewError(fiber.StatusUnprocessableEntity, "invalid reading list item title or url")
	default:
		return err
	}
}
