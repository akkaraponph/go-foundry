package services

import (
	"context"
	"errors"
	"strings"

	"github.com/samber/mo"
	"golang-hexagonal-base/internal/modules/reading_list/domain"
	"golang-hexagonal-base/internal/modules/reading_list/ports"
	tenant "golang-hexagonal-base/internal/modules/tenant/domain"
	"golang-hexagonal-base/internal/platform/database/store"
	apperrors "golang-hexagonal-base/internal/shared/errors"
	"golang-hexagonal-base/internal/shared/pagination"
	"golang-hexagonal-base/internal/shared/serviceopt"
)

var (
	errReadingItemNotFound = apperrors.NotFound("reading_list.not_found", "reading list item not found")
	errInvalidReadingItem  = apperrors.Invalid("reading_list.invalid", "invalid reading list item title or url")
	errInvalidReadingID    = apperrors.Invalid("reading_list.invalid_id", "invalid reading list item id")
)

var _ ports.TenantItemService = (*TenantService)(nil)

// TenantService implements workspace-isolated reading list item use cases.
type TenantService struct {
	auth ports.Authorizer
	uow  *store.UnitOfWork
	deps serviceopt.Deps
	repo ports.TenantItemRepository
}

// NewTenantService constructs a tenant-scoped reading list service.
func NewTenantService(auth ports.Authorizer, uow *store.UnitOfWork, repo ports.TenantItemRepository, opts ...serviceopt.Option) ports.TenantItemService {
	return &TenantService{
		auth: auth,
		uow:  uow,
		repo: repo,
		deps: serviceopt.Apply(opts...),
	}
}

func (s *TenantService) Create(ctx context.Context, actor tenant.UserID, tenantID tenant.TenantID, input ports.ItemInput) mo.Result[domain.Item] {
	if err := ctx.Err(); err != nil {
		return mo.Err[domain.Item](err)
	}
	access, err := s.auth.Require(ctx, actor, tenantID, tenant.PermissionResourcesWrite)
	if err != nil {
		return mo.Err[domain.Item](err)
	}
	record, err := domain.NewItem(s.deps.NewID(), input.Title, input.URL, input.Read, s.deps.Now())
	if err != nil {
		return mo.Err[domain.Item](mapTenantDomainError(err))
	}
	var out domain.Item
	if err := s.uow.UnitOfWork(ctx, func(txCtx context.Context) error {
		txCtx, err := serviceopt.BindTenant(txCtx, s.uow, access)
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

func (s *TenantService) GetByID(ctx context.Context, actor tenant.UserID, tenantID tenant.TenantID, id string) mo.Result[domain.Item] {
	if err := ctx.Err(); err != nil {
		return mo.Err[domain.Item](err)
	}
	access, err := s.auth.Require(ctx, actor, tenantID, tenant.PermissionResourcesRead)
	if err != nil {
		return mo.Err[domain.Item](err)
	}
	id = strings.TrimSpace(id)
	if id == "" {
		return mo.Err[domain.Item](errInvalidReadingID)
	}
	var out domain.Item
	if err := s.uow.UnitOfWork(ctx, func(txCtx context.Context) error {
		txCtx, err := serviceopt.BindTenant(txCtx, s.uow, access)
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

func (s *TenantService) List(ctx context.Context, actor tenant.UserID, tenantID tenant.TenantID, page, pageSize int) mo.Result[ports.ItemPage] {
	if err := ctx.Err(); err != nil {
		return mo.Err[ports.ItemPage](err)
	}
	access, err := s.auth.Require(ctx, actor, tenantID, tenant.PermissionResourcesRead)
	if err != nil {
		return mo.Err[ports.ItemPage](err)
	}
	page, pageSize = pagination.Normalize(page, pageSize)
	var out ports.ItemPage
	if err := s.uow.UnitOfWork(ctx, func(txCtx context.Context) error {
		txCtx, err := serviceopt.BindTenant(txCtx, s.uow, access)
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

func (s *TenantService) Update(ctx context.Context, actor tenant.UserID, tenantID tenant.TenantID, id string, input ports.ItemInput) mo.Result[domain.Item] {
	if err := ctx.Err(); err != nil {
		return mo.Err[domain.Item](err)
	}
	access, err := s.auth.Require(ctx, actor, tenantID, tenant.PermissionResourcesWrite)
	if err != nil {
		return mo.Err[domain.Item](err)
	}
	id = strings.TrimSpace(id)
	if id == "" {
		return mo.Err[domain.Item](errInvalidReadingID)
	}
	var out domain.Item
	if err := s.uow.UnitOfWork(ctx, func(txCtx context.Context) error {
		txCtx, err := serviceopt.BindTenant(txCtx, s.uow, access)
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
		return mo.Err[struct{}](errInvalidReadingID)
	}
	if err := s.uow.UnitOfWork(ctx, func(txCtx context.Context) error {
		txCtx, err := serviceopt.BindTenant(txCtx, s.uow, access)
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
