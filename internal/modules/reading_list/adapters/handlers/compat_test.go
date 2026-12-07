package handlers

import "go-foundry/internal/modules/reading_list/ports"

var (
	_ *ReadingListHandler                                            = (*TenantHandler)(nil)
	_ func(ports.Authorizer, ports.TenantItemService) *TenantHandler = NewTenantHandler
)
