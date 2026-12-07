package handlers

import "go-foundry/internal/modules/reading_list/ports"

// TenantHandler is the previous name of ReadingListHandler.
//
// Deprecated: use ReadingListHandler.
type TenantHandler = ReadingListHandler

// NewTenantHandler constructs a ReadingListHandler.
//
// Deprecated: use NewReadingListHandler.
func NewTenantHandler(auth ports.Authorizer, items ports.TenantItemService) *TenantHandler {
	return NewReadingListHandler(auth, items)
}
