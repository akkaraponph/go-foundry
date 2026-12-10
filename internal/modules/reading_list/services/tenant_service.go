package services

import (
	"context"
	"errors"
	"strings"
	"time"

	coreports "go-foundry/internal/modules/core/ports"
	"go-foundry/internal/modules/reading_list/domain"
	"go-foundry/internal/modules/reading_list/ports"
	"go-foundry/internal/platform/database/store"
	apperrors "go-foundry/internal/shared/errors"
	"go-foundry/internal/shared/helpers"
	"go-foundry/internal/shared/pagination"

	"github.com/samber/mo"
)

var (
	errReadingItemNotFound = apperrors.NotFound("reading_list.not_found", "reading list item not found")
	errInvalidReadingItem  = apperrors.Invalid("reading_list.invalid", "invalid reading list item title or url")
	errInvalidReadingID    = apperrors.Invalid("reading_list.invalid_id", "invalid reading list item id")
)

var _ ports.TenantItemService = (*ReadingListService)(nil)

// ReadingListService implements workspace-isolated reading list item use cases.
type ReadingListService struct {
	auth ports.Authorizer
	uow  *store.UnitOfWork
	repo ports.TenantItemRepository
}

// NewReadingListService constructs a tenant-scoped reading list service.
func NewReadingListService(auth ports.Authorizer, uow *store.UnitOfWork, repo ports.TenantItemRepository) ports.TenantItemService {
	return &ReadingListService{
		auth: auth,
		uow:  uow,
		repo: repo,
	}
}

func (s *ReadingListService) Create(ctx context.Context, actor coreports.UserID, tenantID coreports.TenantID, input ports.ItemInput) mo.Result[domain.Item] {
	if err := ctx.Err(); err != nil {
		return mo.Err[domain.Item](err)
	}
	access, err := s.auth.Require(ctx, actor, tenantID, coreports.PermissionResourcesWrite)
	if err != nil {
		return mo.Err[domain.Item](err)
	}
	record, err := domain.NewItem(helpers.WithIDGenerator(), input.Title, input.URL, input.Read, helpers.WithClock().Truncate(time.Microsecond))
	if err != nil {
		return mo.Err[domain.Item](mapTenantDomainError(err))
	}
	var out domain.Item
	if err := s.uow.UnitOfWork(ctx, func(txCtx context.Context) error {
		txCtx, err := helpers.BindTenant(txCtx, s.uow, access)
		if err != nil {
			return err
		}
		if err := s.repo.CreateReadingListItem(txCtx, access.TenantID, record); err != nil {
			return mapTenantDomainError(err)
		}
		out = record
		return nil
	}); err != nil {
		return mo.Err[domain.Item](err)
	}
	return mo.Ok(out)
}

func (s *ReadingListService) GetByID(ctx context.Context, actor coreports.UserID, tenantID coreports.TenantID, id string) mo.Result[domain.Item] {
	if err := ctx.Err(); err != nil {
		return mo.Err[domain.Item](err)
	}
	access, err := s.auth.Require(ctx, actor, tenantID, coreports.PermissionResourcesRead)
	if err != nil {
		return mo.Err[domain.Item](err)
	}
	id = strings.TrimSpace(id)
	if id == "" {
		return mo.Err[domain.Item](errInvalidReadingID)
	}
	var out domain.Item
	if err := s.uow.UnitOfWork(ctx, func(txCtx context.Context) error {
		txCtx, err := helpers.BindTenant(txCtx, s.uow, access)
		if err != nil {
			return err
		}
		item, err := s.repo.GetReadingListItemByID(txCtx, access.TenantID, id)
		if err := mapTenantDomainError(err); err != nil {
			return err
		}
		out = item
		return nil
	}); err != nil {
		return mo.Err[domain.Item](err)
	}
	return mo.Ok(out)
}

func (s *ReadingListService) List(ctx context.Context, actor coreports.UserID, tenantID coreports.TenantID, page, pageSize int) mo.Result[ports.ItemPage] {
	if err := ctx.Err(); err != nil {
		return mo.Err[ports.ItemPage](err)
	}
	access, err := s.auth.Require(ctx, actor, tenantID, coreports.PermissionResourcesRead)
	if err != nil {
		return mo.Err[ports.ItemPage](err)
	}
	page, pageSize = pagination.Normalize(page, pageSize)
	var out ports.ItemPage
	if err := s.uow.UnitOfWork(ctx, func(txCtx context.Context) error {
		txCtx, err := helpers.BindTenant(txCtx, s.uow, access)
		if err != nil {
			return err
		}
		items, err := s.repo.ListReadingListItems(txCtx, access.TenantID, page, pageSize)
		if err != nil {
			return mapTenantDomainError(err)
		}
		count, err := s.repo.CountReadingListItems(txCtx, access.TenantID)
		if err != nil {
			return mapTenantDomainError(err)
		}
		out = ports.ItemPage{Items: items, Count: count}
		return nil
	}); err != nil {
		return mo.Err[ports.ItemPage](err)
	}
	return mo.Ok(out)
}

func (s *ReadingListService) Update(ctx context.Context, actor coreports.UserID, tenantID coreports.TenantID, id string, input ports.ItemInput) mo.Result[domain.Item] {
	if err := ctx.Err(); err != nil {
		return mo.Err[domain.Item](err)
	}
	access, err := s.auth.Require(ctx, actor, tenantID, coreports.PermissionResourcesWrite)
	if err != nil {
		return mo.Err[domain.Item](err)
	}
	id = strings.TrimSpace(id)
	if id == "" {
		return mo.Err[domain.Item](errInvalidReadingID)
	}
	var out domain.Item
	if err := s.uow.UnitOfWork(ctx, func(txCtx context.Context) error {
		txCtx, err := helpers.BindTenant(txCtx, s.uow, access)
		if err != nil {
			return err
		}
		existing, err := s.repo.GetReadingListItemByID(txCtx, access.TenantID, id)
		if err != nil {
			return mapTenantDomainError(err)
		}
		updated, err := domain.NewItem(existing.ID, input.Title, input.URL, input.Read, existing.CreatedAt)
		if err != nil {
			return mapTenantDomainError(err)
		}
		if err := s.repo.UpdateReadingListItem(txCtx, access.TenantID, updated); err != nil {
			return mapTenantDomainError(err)
		}
		out = updated
		return nil
	}); err != nil {
		return mo.Err[domain.Item](err)
	}
	return mo.Ok(out)
}

func (s *ReadingListService) Delete(ctx context.Context, actor coreports.UserID, tenantID coreports.TenantID, id string) mo.Result[struct{}] {
	if err := ctx.Err(); err != nil {
		return mo.Err[struct{}](err)
	}
	access, err := s.auth.Require(ctx, actor, tenantID, coreports.PermissionResourcesWrite)
	if err != nil {
		return mo.Err[struct{}](err)
	}
	id = strings.TrimSpace(id)
	if id == "" {
		return mo.Err[struct{}](errInvalidReadingID)
	}
	if err := s.uow.UnitOfWork(ctx, func(txCtx context.Context) error {
		txCtx, err := helpers.BindTenant(txCtx, s.uow, access)
		if err != nil {
			return err
		}
		if err := s.repo.DeleteReadingListItem(txCtx, access.TenantID, id); err != nil {
			return mapTenantDomainError(err)
		}
		return nil
	}); err != nil {
		return mo.Err[struct{}](err)
	}
	return mo.Ok(struct{}{})
}

func mapTenantDomainError(err error) error {
	if err == nil {
		return nil
	}
	switch {
	case errors.Is(err, domain.ErrItemNotFound):
		return errReadingItemNotFound.Wrap(err)
	case errors.Is(err, domain.ErrInvalidItem):
		return errInvalidReadingItem.Wrap(err)
	case errors.Is(err, domain.ErrInvalidItemID):
		return errInvalidReadingID.Wrap(err)
	default:
		return err
	}
}
