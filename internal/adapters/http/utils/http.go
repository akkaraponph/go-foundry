package utils

import (
	"bytes"
	"crypto/rand"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"regexp"
	"strconv"
	"strings"
	"time"

	"go-foundry/internal/shared/helpers"
	"go-foundry/internal/shared/pagination"

	"github.com/gofiber/fiber/v3"
)

const RequestTimeout = 5 * time.Second

var safeCorrelationID = regexp.MustCompile(`^[a-zA-Z0-9._:-]{1,128}$`)

// CorrelationMiddleware propagates a validated X-Request-ID header or generates
// one, attaching it to the Fiber request context for structured logs.
func CorrelationMiddleware() fiber.Handler {
	return func(c fiber.Ctx) error {
		corrID := strings.TrimSpace(c.Get("X-Request-ID"))
		if !safeCorrelationID.MatchString(corrID) {
			corrID = strings.ToLower(rand.Text())
		}
		corrID = strings.Clone(corrID)
		c.Set("X-Request-ID", corrID)
		c.SetContext(helpers.WithCorrelationID(c.Context(), corrID))
		return c.Next()
	}
}

// StrictBool rejects JSON null instead of coercing it to false.
type StrictBool bool

func (b *StrictBool) UnmarshalJSON(data []byte) error {
	trimmed := bytes.TrimSpace(data)
	if bytes.Equal(trimmed, []byte("null")) {
		return errors.New("boolean field must not be null")
	}
	var raw bool
	if err := json.Unmarshal(trimmed, &raw); err != nil {
		return err
	}
	*b = StrictBool(raw)
	return nil
}

// DecodeStrictJSON enforces application/json and decodes one JSON value while
// rejecting unknown fields.
func DecodeStrictJSON(c fiber.Ctx, dst any) error {
	mediaType, _, err := mime.ParseMediaType(c.Get(fiber.HeaderContentType))
	if err != nil || mediaType != fiber.MIMEApplicationJSON {
		return fiber.NewError(fiber.StatusUnsupportedMediaType, "application/json required")
	}
	body := c.Body()
	if len(bytes.TrimSpace(body)) == 0 {
		return fiber.NewError(fiber.StatusBadRequest, "invalid JSON body")
	}
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		return fiber.NewError(fiber.StatusBadRequest, "invalid JSON body")
	}
	var trailing any
	if err := dec.Decode(&trailing); !errors.Is(err, io.EOF) {
		return fiber.NewError(fiber.StatusBadRequest, "invalid JSON body")
	}
	return nil
}

// BindPathParam extracts and clones a required nonblank URI parameter.
func BindPathParam(c fiber.Ctx, name, invalidMsg string) (string, error) {
	val := strings.TrimSpace(c.Params(name))
	if val == "" {
		return "", fiber.NewError(fiber.StatusBadRequest, invalidMsg)
	}
	return strings.Clone(val), nil
}

// BindPagination parses optional page and page_size query parameters.
func BindPagination(c fiber.Ctx) (page, pageSize int, err error) {
	return BindPaginationWithFilter(c, "")
}

func BindPaginationWithFilter(c fiber.Ctx, filter string) (page, pageSize int, err error) {
	var request struct {
		Page     string `query:"page"`
		PageSize string `query:"page_size"`
	}
	if err := c.Bind().Query(&request); err != nil {
		return 0, 0, fiber.NewError(fiber.StatusBadRequest, "invalid pagination")
	}
	for name := range c.Queries() {
		if name != "page" && name != "page_size" && (filter == "" || name != filter) {
			return 0, 0, fiber.NewError(fiber.StatusBadRequest, "unknown query parameter")
		}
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
