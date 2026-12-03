// Package dto holds the HTTP request and response shapes for the reading list handlers.
package dto

import (
	"time"

	"golang-hexagonal-base/internal/adapters/http/tenanthttp"
	"golang-hexagonal-base/internal/modules/reading_list/domain"
)

// ItemRequest is the body of an unscoped reading list item create or update.
type ItemRequest struct {
	Title string `json:"title"`
	URL   string `json:"url"`
	Read  bool   `json:"read"`
}

// TenantItemRequest is the body of a workspace-scoped item create or update.
// Pointer and strict fields let the handler reject omitted or mistyped values.
type TenantItemRequest struct {
	Title *string               `json:"title"`
	URL   *string               `json:"url"`
	Read  tenanthttp.StrictBool `json:"read"`
}

// ItemResponse is a reading list item as returned to clients.
type ItemResponse struct {
	ID        string    `json:"id"`
	Title     string    `json:"title"`
	URL       string    `json:"url"`
	Read      bool      `json:"read"`
	CreatedAt time.Time `json:"created_at"`
}

// ItemFromDomain maps a reading list item to its response.
func ItemFromDomain(item domain.Item) ItemResponse {
	return ItemResponse{ID: item.ID, Title: item.Title, URL: item.URL, Read: item.Read, CreatedAt: item.CreatedAt}
}
