package handlers

import "go-foundry/internal/modules/journal/ports"

var (
	_ *JournalHandler                                           = (*Handler)(nil)
	_ func(ports.Authorizer, ports.TenantEntryService) *Handler = NewHandler
)
