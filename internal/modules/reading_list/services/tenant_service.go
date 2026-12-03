package services

import (
	"context"
	"errors"
	"strings"

	"github.com/samber/mo"
	"golang-hexagonal-base/internal/modules/reading_list/domain"
	"golang-hexagonal-base/internal/modules/reading_list/ports"
	tenant "golang-hexagonal-base/internal/modules/tenant/domain"
	apperrors "golang-hexagonal-base/internal/shared/errors"
	"golang-hexagonal-base/internal/shared/pagination"
	"golang-hexagonal-base/internal/shared/serviceopt"
	"golang-hexagonal-base/internal/shared/transaction"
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
	uow  ports.TenantUnitOfWork
	deps serviceopt.Deps
	repo ports.TenantItemRepository
}

// NewTenantService constructs a tenant-scoped reading list service.
func NewTenantService(auth ports.Authorizer, uow ports.TenantUnitOfWork, repo ports.TenantItemRepository, opts ...serviceopt.Option) ports.TenantItemService {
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
	return mo.TupleToResult(transaction.DoTenant(ctx, s.uow, access, func(txCtx context.Context) (domain.Item, error) {
		if err := s.repo.Create(txCtx, access.TenantID, record); err != nil {
			return domain.Item{}, mapTenantDomainError(err)
		}
		return record, nil
	}))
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
	return mo.TupleToResult(transaction.DoTenant(ctx, s.uow, access, func(txCtx context.Context) (domain.Item, error) {
		item, err := s.repo.GetByID(txCtx, access.TenantID, id)
		return item, mapTenantDomainError(err)
	}))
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
	return mo.TupleToResult(transaction.DoTenant(ctx, s.uow, access, func(txCtx context.Context) (ports.ItemPage, error) {
		items, err := s.repo.List(txCtx, access.TenantID, page, pageSize)
		if err != nil {
			return ports.ItemPage{}, mapTenantDomainError(err)
		}
		count, err := s.repo.Count(txCtx, access.TenantID)
		if err != nil {
			return ports.ItemPage{}, mapTenantDomainError(err)
		}
		return ports.ItemPage{Items: items, Count: count}, nil
	}))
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
	return mo.TupleToResult(transaction.DoTenant(ctx, s.uow, access, func(txCtx context.Context) (domain.Item, error) {
		existing, err := s.repo.GetByID(txCtx, access.TenantID, id)
		if err != nil {
			return domain.Item{}, mapTenantDomainError(err)
		}
		updated, err := domain.NewItem(existing.ID, input.Title, input.URL, input.Read, existing.CreatedAt)
		if err != nil {
			return domain.Item{}, mapTenantDomainError(err)
		}
		if err := s.repo.Update(txCtx, access.TenantID, updated); err != nil {
			return domain.Item{}, mapTenantDomainError(err)
		}
		return updated, nil
	}))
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
	return mo.TupleToResult(transaction.DoTenant(ctx, s.uow, access, func(txCtx context.Context) (struct{}, error) {
		if err := s.repo.Delete(txCtx, access.TenantID, id); err != nil {
			return struct{}{}, mapTenantDomainError(err)
		}
		return struct{}{}, nil
	}))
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
