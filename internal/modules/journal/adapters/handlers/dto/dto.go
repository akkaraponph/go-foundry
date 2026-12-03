// Package dto holds the HTTP request and response shapes for the journal handlers.
package dto

import (
	"time"

	"golang-hexagonal-base/internal/modules/journal/domain"
)

// EntryRequest is the body of a workspace-scoped journal entry create or update.
// Pointer fields let the handler reject omitted values.
type EntryRequest struct {
	Title *string `json:"title"`
	Body  *string `json:"body"`
}

// EntryResponse is a journal entry as returned to clients.
type EntryResponse struct {
	ID        string    `json:"id"`
	Title     string    `json:"title"`
	Body      string    `json:"body"`
	CreatedAt time.Time `json:"created_at"`
}

// EntryFromDomain maps a journal entry to its response.
func EntryFromDomain(entry domain.Entry) EntryResponse {
	return EntryResponse{ID: entry.ID, Title: entry.Title, Body: entry.Body, CreatedAt: entry.CreatedAt}
}
