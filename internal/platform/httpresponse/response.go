// Package httpresponse writes the API's standard JSON envelope.
//
// Every response body has the same four fields. Successful requests always
// use HTTP 200; failed requests keep their HTTP error status, and the envelope
// repeats it in status_code.
package httpresponse

import (
	"github.com/gofiber/fiber/v3"
)

// Envelope is the JSON body of every API response. M is the metadata type.
type Envelope[T, M any] struct {
	StatusCode int    `json:"status_code"`
	Data       T      `json:"data"`
	Message    string `json:"message"`
	Metadata   M      `json:"metadata"`
}

// Pagination describes the page a list response holds.
type Pagination struct {
	Page     int `json:"page"`
	PageSize int `json:"page_size"`
	Count    int `json:"count"`
}

// PageMetadata is the metadata of a paginated list response.
type PageMetadata struct {
	Pagination Pagination `json:"pagination"`
}

// Created writes a 201 response with data and no metadata.
func Created[T any](c fiber.Ctx, data T, message string) error {
	return c.Status(fiber.StatusCreated).JSON(Envelope[T, any]{
		StatusCode: fiber.StatusCreated,
		Data:       data,
		Message:    message,
	})
}

// OK writes a 200 response with data and no metadata.
func OK[T any](c fiber.Ctx, data T, message string) error {
	return OKWithMetadata[T, any](c, data, message, nil)
}

// OKWithMetadata writes a 200 response with data and metadata.
func OKWithMetadata[T, M any](c fiber.Ctx, data T, message string, metadata M) error {
	return c.Status(fiber.StatusOK).JSON(Envelope[T, M]{
		StatusCode: fiber.StatusOK,
		Data:       data,
		Message:    message,
		Metadata:   metadata,
	})
}

// Page writes a 200 response for one page of items.
func Page[T any](c fiber.Ctx, items []T, message string, page, pageSize int) error {
	if items == nil {
		items = []T{}
	}
	return OKWithMetadata(c, items, message, PageMetadata{Pagination: Pagination{
		Page: page, PageSize: pageSize, Count: len(items),
	}})
}

// PageWithCount writes a 200 response for one page of items with a scoped count.
func PageWithCount[T any](c fiber.Ctx, items []T, message string, page, pageSize, count int) error {
	if items == nil {
		items = []T{}
	}
	return OKWithMetadata(c, items, message, PageMetadata{Pagination: Pagination{
		Page: page, PageSize: pageSize, Count: count,
	}})
}

// MapSlice maps each item to its response shape with fn. The result is never
// nil, so an empty input marshals as [] rather than null.
func MapSlice[S, D any](items []S, fn func(S) D) []D {
	out := make([]D, 0, len(items))
	for _, item := range items {
		out = append(out, fn(item))
	}
	return out
}

// PageMapped maps items to response DTOs with fn and writes them with Page.
func PageMapped[S, D any](c fiber.Ctx, items []S, fn func(S) D, message string, page, pageSize int) error {
	return Page(c, MapSlice(items, fn), message, page, pageSize)
}

// PageMappedWithCount maps items to response DTOs with fn and writes them with
// PageWithCount, reporting the scoped total count.
func PageMappedWithCount[S, D any](c fiber.Ctx, items []S, fn func(S) D, message string, page, pageSize, count int) error {
	return PageWithCount(c, MapSlice(items, fn), message, page, pageSize, count)
}

// NoContent writes an empty 204 No Content response.
func NoContent(c fiber.Ctx) error {
	return c.SendStatus(fiber.StatusNoContent)
}

// Error writes an error response with the given HTTP status and a safe message.
func Error(c fiber.Ctx, status int, message string) error {
	return c.Status(status).JSON(Envelope[any, any]{
		StatusCode: status,
		Message:    message,
	})
}
