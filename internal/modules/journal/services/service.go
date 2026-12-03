package services

import (
	"context"
	"errors"
	"strings"

	"github.com/samber/mo"
	"golang-hexagonal-base/internal/modules/journal/domain"
	"golang-hexagonal-base/internal/modules/journal/ports"
	tenant "golang-hexagonal-base/internal/modules/tenant/domain"
	"golang-hexagonal-base/internal/platform/database/store"
	apperrors "golang-hexagonal-base/internal/shared/errors"
	"golang-hexagonal-base/internal/shared/pagination"
	"golang-hexagonal-base/internal/shared/serviceopt"
)

var (
	errEntryNotFound  = apperrors.NotFound("journal.not_found", "journal entry not found")
	errInvalidEntry   = apperrors.Invalid("journal.invalid", "invalid journal entry title or body")
	errInvalidEntryID = apperrors.Invalid("journal.invalid_id", "invalid journal entry id")
)

var _ ports.TenantEntryService = (*TenantService)(nil)

// TenantService implements workspace-isolated journal entry use cases. It owns
// each use case's transaction: it opens it with uow.UnitOfWork, binds the
// authorized tenant to it, and passes the bound context to the repository.
type TenantService struct {
	auth ports.Authorizer
	uow  *store.UnitOfWork
	deps serviceopt.Deps
	repo ports.TenantEntryRepository
}

// NewTenantService constructs a tenant-scoped journal service.
func NewTenantService(auth ports.Authorizer, uow *store.UnitOfWork, repo ports.TenantEntryRepository, opts ...serviceopt.Option) ports.TenantEntryService {
	return &TenantService{auth: auth, uow: uow, repo: repo, deps: serviceopt.Apply(opts...)}
}

func (s *TenantService) Create(ctx context.Context, actor tenant.UserID, tenantID tenant.TenantID, input ports.EntryInput) mo.Result[domain.Entry] {
	if err := ctx.Err(); err != nil {
		return mo.Err[domain.Entry](err)
	}
	access, err := s.auth.Require(ctx, actor, tenantID, tenant.PermissionResourcesWrite)
	if err != nil {
		return mo.Err[domain.Entry](err)
	}
	record, err := domain.NewEntry(s.deps.NewID(), input.Title, input.Body, s.deps.Now())
	if err != nil {
		return mo.Err[domain.Entry](mapEntryError(err))
	}
	if err := s.uow.UnitOfWork(ctx, func(txCtx context.Context) error {
		txCtx, err := serviceopt.BindTenant(txCtx, s.uow, access)
		if err != nil {
			return err
		}
		return mapEntryError(s.repo.CreateJournalEntry(txCtx, access.TenantID, record))
	}); err != nil {
		return mo.Err[domain.Entry](err)
	}
	return mo.Ok(record)
}

func (s *TenantService) GetByID(ctx context.Context, actor tenant.UserID, tenantID tenant.TenantID, id string) mo.Result[domain.Entry] {
	if err := ctx.Err(); err != nil {
		return mo.Err[domain.Entry](err)
	}
	access, err := s.auth.Require(ctx, actor, tenantID, tenant.PermissionResourcesRead)
	if err != nil {
		return mo.Err[domain.Entry](err)
	}
	id = strings.TrimSpace(id)
	if id == "" {
		return mo.Err[domain.Entry](errInvalidEntryID)
	}
	var out domain.Entry
	if err := s.uow.UnitOfWork(ctx, func(txCtx context.Context) error {
		txCtx, err := serviceopt.BindTenant(txCtx, s.uow, access)
		if err != nil {
			return err
		}
		entry, err := s.repo.GetJournalEntryByID(txCtx, access.TenantID, id)
		if err != nil {
			return mapEntryError(err)
		}
		out = entry
		return nil
	}); err != nil {
		return mo.Err[domain.Entry](err)
	}
	return mo.Ok(out)
}

func (s *TenantService) List(ctx context.Context, actor tenant.UserID, tenantID tenant.TenantID, page, pageSize int) mo.Result[ports.EntryPage] {
	if err := ctx.Err(); err != nil {
		return mo.Err[ports.EntryPage](err)
	}
	access, err := s.auth.Require(ctx, actor, tenantID, tenant.PermissionResourcesRead)
	if err != nil {
		return mo.Err[ports.EntryPage](err)
	}
	page, pageSize = pagination.Normalize(page, pageSize)
	var out ports.EntryPage
	if err := s.uow.UnitOfWork(ctx, func(txCtx context.Context) error {
		txCtx, err := serviceopt.BindTenant(txCtx, s.uow, access)
		if err != nil {
			return err
		}
		items, err := s.repo.ListJournalEntries(txCtx, access.TenantID, page, pageSize)
		if err != nil {
			return mapEntryError(err)
		}
		count, err := s.repo.CountJournalEntries(txCtx, access.TenantID)
		if err != nil {
			return mapEntryError(err)
		}
		out = ports.EntryPage{Items: items, Count: count}
		return nil
	}); err != nil {
		return mo.Err[ports.EntryPage](err)
	}
	return mo.Ok(out)
}

// Update replaces an entry's editable fields. The read only supplies the
// immutable created-at value; the write is a single conditional UPDATE, so
// concurrent updates serialize on the row lock and the last committed one wins
// whole, and an update racing a delete reports not found instead of resurrecting the row.
func (s *TenantService) Update(ctx context.Context, actor tenant.UserID, tenantID tenant.TenantID, id string, input ports.EntryInput) mo.Result[domain.Entry] {
	if err := ctx.Err(); err != nil {
		return mo.Err[domain.Entry](err)
	}
	access, err := s.auth.Require(ctx, actor, tenantID, tenant.PermissionResourcesWrite)
	if err != nil {
		return mo.Err[domain.Entry](err)
	}
	id = strings.TrimSpace(id)
	if id == "" {
		return mo.Err[domain.Entry](errInvalidEntryID)
	}
	var out domain.Entry
	if err := s.uow.UnitOfWork(ctx, func(txCtx context.Context) error {
		txCtx, err := serviceopt.BindTenant(txCtx, s.uow, access)
		if err != nil {
			return err
		}
		existing, err := s.repo.GetJournalEntryByID(txCtx, access.TenantID, id)
		if err != nil {
			return mapEntryError(err)
		}
		updated, err := domain.NewEntry(existing.ID, input.Title, input.Body, existing.CreatedAt)
		if err != nil {
			return mapEntryError(err)
		}
		if err := s.repo.UpdateJournalEntry(txCtx, access.TenantID, updated); err != nil {
			return mapEntryError(err)
		}
		out = updated
		return nil
	}); err != nil {
		return mo.Err[domain.Entry](err)
	}
	return mo.Ok(out)
}

func (s *TenantService) Delete(ctx context.Context, actor tenant.UserID, tenantID tenant.TenantID, id string) mo.Result[struct{}] {
	if err := ctx.Err(); err != nil {
		return mo.Err[struct{}](err)
	}
	access, err := s.auth.Require(ctx, actor, tenantID, tenant.PermissionResourcesWrite)
	if err != nil {
		return mo.Err[struct{}](err)
	}
	id = strings.TrimSpace(id)
	if id == "" {
		return mo.Err[struct{}](errInvalidEntryID)
	}
	if err := s.uow.UnitOfWork(ctx, func(txCtx context.Context) error {
		txCtx, err := serviceopt.BindTenant(txCtx, s.uow, access)
		if err != nil {
			return err
		}
		return mapEntryError(s.repo.DeleteJournalEntry(txCtx, access.TenantID, id))
	}); err != nil {
		return mo.Err[struct{}](err)
	}
	return mo.Ok(struct{}{})
}

func mapEntryError(err error) error {
	if err == nil {
		return nil
	}
	switch {
	case errors.Is(err, ports.ErrEntryNotFound):
		return errEntryNotFound.Wrap(err)
	case errors.Is(err, domain.ErrInvalidEntry):
		return errInvalidEntry.Wrap(err)
	case errors.Is(err, domain.ErrInvalidEntryID):
		return errInvalidEntryID.Wrap(err)
	default:
		return err
	}
}
