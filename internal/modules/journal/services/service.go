package services

import (
	"context"
	"errors"
	"strings"
	"time"

	coreports "go-foundry/internal/modules/core/ports"
	"go-foundry/internal/modules/journal/domain"
	"go-foundry/internal/modules/journal/ports"
	"go-foundry/internal/platform/database/store"
	apperrors "go-foundry/internal/shared/errors"
	"go-foundry/internal/shared/helpers"
	"go-foundry/internal/shared/pagination"

	"github.com/samber/mo"
)

var (
	errEntryNotFound  = apperrors.NotFound("journal.not_found", "journal entry not found")
	errInvalidEntry   = apperrors.Invalid("journal.invalid", "invalid journal entry title or body")
	errInvalidEntryID = apperrors.Invalid("journal.invalid_id", "invalid journal entry id")
)

var _ ports.TenantEntryService = (*JournalService)(nil)

// JournalService implements workspace-isolated journal entry use cases. It owns
// each use case's transaction: it opens it with uow.UnitOfWork, binds the
// authorized tenant to it, and passes the bound context to the repository.
type JournalService struct {
	auth ports.Authorizer
	uow  *store.UnitOfWork
	repo ports.TenantEntryRepository
}

// NewJournalService constructs a tenant-scoped journal service.
func NewJournalService(auth ports.Authorizer, uow *store.UnitOfWork, repo ports.TenantEntryRepository) ports.TenantEntryService {
	return &JournalService{auth: auth, uow: uow, repo: repo}
}

func (s *JournalService) Create(ctx context.Context, actor coreports.UserID, tenantID coreports.TenantID, input ports.EntryInput) mo.Result[domain.Entry] {
	if err := ctx.Err(); err != nil {
		return mo.Err[domain.Entry](err)
	}
	access, err := s.auth.Require(ctx, actor, tenantID, coreports.PermissionResourcesWrite)
	if err != nil {
		return mo.Err[domain.Entry](err)
	}
	record, err := domain.NewEntry(helpers.WithIDGenerator(), input.Title, input.Body, helpers.WithClock().Truncate(time.Microsecond))
	if err != nil {
		return mo.Err[domain.Entry](mapEntryError(err))
	}
	if err := s.uow.UnitOfWork(ctx, func(txCtx context.Context) error {
		txCtx, err := helpers.BindTenant(txCtx, s.uow, access)
		if err != nil {
			return err
		}
		return mapEntryError(s.repo.CreateJournalEntry(txCtx, access.TenantID, record))
	}); err != nil {
		return mo.Err[domain.Entry](err)
	}
	return mo.Ok(record)
}

func (s *JournalService) GetByID(ctx context.Context, actor coreports.UserID, tenantID coreports.TenantID, id string) mo.Result[domain.Entry] {
	if err := ctx.Err(); err != nil {
		return mo.Err[domain.Entry](err)
	}
	access, err := s.auth.Require(ctx, actor, tenantID, coreports.PermissionResourcesRead)
	if err != nil {
		return mo.Err[domain.Entry](err)
	}
	id = strings.TrimSpace(id)
	if id == "" {
		return mo.Err[domain.Entry](errInvalidEntryID)
	}
	var out domain.Entry
	if err := s.uow.UnitOfWork(ctx, func(txCtx context.Context) error {
		txCtx, err := helpers.BindTenant(txCtx, s.uow, access)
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

func (s *JournalService) List(ctx context.Context, actor coreports.UserID, tenantID coreports.TenantID, page, pageSize int) mo.Result[ports.EntryPage] {
	if err := ctx.Err(); err != nil {
		return mo.Err[ports.EntryPage](err)
	}
	access, err := s.auth.Require(ctx, actor, tenantID, coreports.PermissionResourcesRead)
	if err != nil {
		return mo.Err[ports.EntryPage](err)
	}
	page, pageSize = pagination.Normalize(page, pageSize)
	var out ports.EntryPage
	if err := s.uow.UnitOfWork(ctx, func(txCtx context.Context) error {
		txCtx, err := helpers.BindTenant(txCtx, s.uow, access)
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
func (s *JournalService) Update(ctx context.Context, actor coreports.UserID, tenantID coreports.TenantID, id string, input ports.EntryInput) mo.Result[domain.Entry] {
	if err := ctx.Err(); err != nil {
		return mo.Err[domain.Entry](err)
	}
	access, err := s.auth.Require(ctx, actor, tenantID, coreports.PermissionResourcesWrite)
	if err != nil {
		return mo.Err[domain.Entry](err)
	}
	id = strings.TrimSpace(id)
	if id == "" {
		return mo.Err[domain.Entry](errInvalidEntryID)
	}
	var out domain.Entry
	if err := s.uow.UnitOfWork(ctx, func(txCtx context.Context) error {
		txCtx, err := helpers.BindTenant(txCtx, s.uow, access)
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

func (s *JournalService) Delete(ctx context.Context, actor coreports.UserID, tenantID coreports.TenantID, id string) mo.Result[struct{}] {
	if err := ctx.Err(); err != nil {
		return mo.Err[struct{}](err)
	}
	access, err := s.auth.Require(ctx, actor, tenantID, coreports.PermissionResourcesWrite)
	if err != nil {
		return mo.Err[struct{}](err)
	}
	id = strings.TrimSpace(id)
	if id == "" {
		return mo.Err[struct{}](errInvalidEntryID)
	}
	if err := s.uow.UnitOfWork(ctx, func(txCtx context.Context) error {
		txCtx, err := helpers.BindTenant(txCtx, s.uow, access)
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
