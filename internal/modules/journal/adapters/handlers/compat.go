package handlers

import "go-foundry/internal/modules/journal/ports"

// Handler is the previous name of JournalHandler.
//
// Deprecated: use JournalHandler.
type Handler = JournalHandler

// NewHandler constructs a JournalHandler.
//
// Deprecated: use NewJournalHandler.
func NewHandler(auth ports.Authorizer, entries ports.TenantEntryService) *Handler {
	return NewJournalHandler(auth, entries)
}
