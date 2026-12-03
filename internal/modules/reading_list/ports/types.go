package ports

import (
	"golang-hexagonal-base/internal/modules/reading_list/domain"
	tenant "golang-hexagonal-base/internal/modules/tenant/domain"
)

// Re-export the tenant identifiers used by the module's port contracts.
type (
	TenantID   = tenant.TenantID
	UserID     = tenant.UserID
	Permission = tenant.Permission
	Access     = tenant.Access
)

// ItemInput contains the complete editable fields for a reading list item.
type ItemInput struct {
	Title string
	URL   string
	Read  bool
}

// ItemPage pairs one page of reading list items with the workspace's total item count.
type ItemPage struct {
	Items []domain.Item
	Count int
}
