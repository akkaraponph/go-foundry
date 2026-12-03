// Package handlers is the journal module's HTTP adapter.
package handlers

import (
	"context"
	"errors"
	"golang-hexagonal-base/internal/modules/journal/adapters/handlers/dto"
	"mime"
	"strconv"
	"strings"
	"time"

	"github.com/gofiber/fiber/v3"
	"golang-hexagonal-base/internal/modules/journal/domain"
	"golang-hexagonal-base/internal/modules/journal/ports"
	"golang-hexagonal-base/internal/platform/httpresponse"
	"golang-hexagonal-base/internal/shared/pagination"
)

const (
	requestTimeout = 5 * time.Second
	maxTitleLength = 200
	maxBodyLength  = 10_000
)

// Handler serves the journal entry HTTP endpoints.
type Handler struct {
	entries ports.EntryService
}

// NewHandler constructs a handler for the journal entry use cases.
func NewHandler(entries ports.EntryService) *Handler {
	return &Handler{entries: entries}
}

func (h *Handler) Create(c fiber.Ctx) error {
	input, err := bindEntryInput(c)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(c.Context(), requestTimeout)
	defer cancel()
	entry, err := h.entries.CreateJournalEntry(ctx, input).Get()
	if err != nil {
		return mapError(err)
	}
	return httpresponse.OK(c, dto.EntryFromDomain(entry), "journal entry created")
}

func (h *Handler) GetByID(c fiber.Ctx) error {
	id, err := bindID(c)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(c.Context(), requestTimeout)
	defer cancel()
	entry, err := h.entries.GetJournalEntryByID(ctx, id).Get()
	if err != nil {
		return mapError(err)
	}
	return httpresponse.OK(c, dto.EntryFromDomain(entry), "journal entry retrieved")
}

func (h *Handler) List(c fiber.Ctx) error {
	page, pageSize, err := bindPage(c)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(c.Context(), requestTimeout)
	defer cancel()
	entries, err := h.entries.ListJournalEntries(ctx, page, pageSize).Get()
	if err != nil {
		return mapError(err)
	}
	return httpresponse.PageMapped(c, entries, dto.EntryFromDomain, "journal entries retrieved", page, pageSize)
}

func (h *Handler) Update(c fiber.Ctx) error {
	id, err := bindID(c)
	if err != nil {
		return err
	}
	input, err := bindEntryInput(c)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(c.Context(), requestTimeout)
	defer cancel()
	entry, err := h.entries.UpdateJournalEntry(ctx, id, input).Get()
	if err != nil {
		return mapError(err)
	}
	return httpresponse.OK(c, dto.EntryFromDomain(entry), "journal entry updated")
}

func (h *Handler) Delete(c fiber.Ctx) error {
	id, err := bindID(c)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(c.Context(), requestTimeout)
	defer cancel()
	if _, err := h.entries.DeleteJournalEntry(ctx, id).Get(); err != nil {
		return mapError(err)
	}
	return httpresponse.OK[any](c, nil, "journal entry deleted")
}

// bindEntryInput reads and validates a JSON entry body. The returned strings
// are copies, so they stay valid after the handler returns.
func bindEntryInput(c fiber.Ctx) (ports.EntryInput, error) {
	mediaType, _, err := mime.ParseMediaType(c.Get(fiber.HeaderContentType))
	if err != nil || mediaType != fiber.MIMEApplicationJSON {
		return ports.EntryInput{}, fiber.NewError(fiber.StatusUnsupportedMediaType, "application/json required")
	}
	var request dto.EntryRequest
	if err := c.Bind().Body(&request); err != nil {
		return ports.EntryInput{}, fiber.NewError(fiber.StatusBadRequest, "invalid JSON body")
	}
	title := strings.TrimSpace(request.Title)
	body := strings.TrimSpace(request.Body)
	if title == "" || len(title) > maxTitleLength || body == "" || len(body) > maxBodyLength {
		return ports.EntryInput{}, fiber.NewError(fiber.StatusUnprocessableEntity, "invalid journal entry title or body")
	}
	return ports.EntryInput{Title: strings.Clone(title), Body: strings.Clone(body)}, nil
}

func bindID(c fiber.Ctx) (string, error) {
	var request struct {
		ID string `uri:"id"`
	}
	if err := c.Bind().URI(&request); err != nil || strings.TrimSpace(request.ID) == "" {
		return "", fiber.NewError(fiber.StatusBadRequest, "invalid journal entry id")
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

// mapError turns the journal module's errors into client-safe HTTP errors.
// Anything else is returned unchanged; the app's error handler logs it and
// answers 500 without details.
func mapError(err error) error {
	switch {
	case errors.Is(err, ports.ErrEntryNotFound):
		return fiber.NewError(fiber.StatusNotFound, "journal entry not found")
	case errors.Is(err, domain.ErrInvalidEntryID):
		return fiber.NewError(fiber.StatusBadRequest, "invalid journal entry id")
	case errors.Is(err, domain.ErrInvalidEntry):
		return fiber.NewError(fiber.StatusUnprocessableEntity, "invalid journal entry title or body")
	default:
		return err
	}
}
