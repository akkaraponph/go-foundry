package ports

import (
	"context"
	"errors"

	"golang-hexagonal-base/internal/modules/journal/domain"
	tenant "golang-hexagonal-base/internal/modules/tenant/domain"

	"github.com/samber/mo"
)

var ErrEntryNotFound = errors.New("journal entry not found")

// TenantEntryRepository is the tenant-scoped persistence port for journal
// entries. Every method takes the tenant ID explicitly and must run inside a
// transaction the service opened and bound to that tenant.
type TenantEntryRepository interface {
	CreateJournalEntry(ctx context.Context, tenantID tenant.TenantID, entry domain.Entry) error
	GetJournalEntryByID(ctx context.Context, tenantID tenant.TenantID, id string) (domain.Entry, error)
	ListJournalEntries(ctx context.Context, tenantID tenant.TenantID, page, pageSize int) ([]domain.Entry, error)
	CountJournalEntries(ctx context.Context, tenantID tenant.TenantID) (int, error)
	UpdateJournalEntry(ctx context.Context, tenantID tenant.TenantID, entry domain.Entry) error
	DeleteJournalEntry(ctx context.Context, tenantID tenant.TenantID, id string) error
}

// Authorizer verifies tenant membership and permission before resource access.
type Authorizer interface {
	Require(ctx context.Context, actor tenant.UserID, tenantID tenant.TenantID, permission tenant.Permission) (tenant.Access, error)
}

// EntryInput contains the complete editable fields for a journal entry.
type EntryInput struct {
	Title string
	Body  string
}

// EntryPage pairs one page of journal entries with the workspace's total entry count.
type EntryPage struct {
	Items []domain.Entry
	Count int
}

// TenantEntryService is the inbound port for workspace-isolated journal use cases.
type TenantEntryService interface {
	Create(ctx context.Context, actor tenant.UserID, tenantID tenant.TenantID, input EntryInput) mo.Result[domain.Entry]
	GetByID(ctx context.Context, actor tenant.UserID, tenantID tenant.TenantID, id string) mo.Result[domain.Entry]
	List(ctx context.Context, actor tenant.UserID, tenantID tenant.TenantID, page, pageSize int) mo.Result[EntryPage]
	Update(ctx context.Context, actor tenant.UserID, tenantID tenant.TenantID, id string, input EntryInput) mo.Result[domain.Entry]
	Delete(ctx context.Context, actor tenant.UserID, tenantID tenant.TenantID, id string) mo.Result[struct{}]
}
