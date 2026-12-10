package services

import (
	"context"
	"time"

	coreports "go-foundry/internal/modules/core/ports"
	"go-foundry/internal/modules/todo/domain"
	"go-foundry/internal/modules/todo/ports"
	"go-foundry/internal/platform/database/store"
	apperrors "go-foundry/internal/shared/errors"
	"go-foundry/internal/shared/helpers"
	"go-foundry/internal/shared/pagination"

	"github.com/samber/mo"
)

var (
	errInvalidLabelID   = apperrors.Invalid("label.invalid_id", "invalid label id")
	errInvalidLabelName = apperrors.Invalid("label.invalid_name", domain.ErrInvalidLabelName.Error())
)

var _ ports.TenantLabelService = (*LabelService)(nil)

// LabelService implements workspace label and todo association use cases.
type LabelService struct {
	auth ports.Authorizer
	uow  *store.UnitOfWork
	repo ports.TenantLabelRepository
}

func NewLabelService(auth ports.Authorizer, uow *store.UnitOfWork, repo ports.TenantLabelRepository) ports.TenantLabelService {
	return &LabelService{auth: auth, uow: uow, repo: repo}
}

func (s *LabelService) CreateLabel(ctx context.Context, actor coreports.UserID, tenantID coreports.TenantID, name string) mo.Result[domain.Label] {
	access, err := s.auth.Require(ctx, actor, tenantID, coreports.PermissionResourcesWrite)
	if err != nil {
		return mo.Err[domain.Label](err)
	}
	name, err = domain.NormalizeLabelName(name)
	if err != nil {
		return mo.Err[domain.Label](errInvalidLabelName.Wrap(err))
	}
	var out domain.Label
	if err := s.uow.UnitOfWork(ctx, func(txCtx context.Context) error {
		txCtx, err := helpers.BindTenant(txCtx, s.uow, access)
		if err != nil {
			return err
		}
		record := domain.Label{
			ID:          helpers.WithIDGenerator(),
			WorkspaceID: string(access.TenantID),
			Name:        name,
			CreatedAt:   helpers.WithClock().UTC().Truncate(time.Microsecond),
		}
		if err := s.repo.CreateLabel(txCtx, access.TenantID, record); err != nil {
			return err
		}
		out = record
		return nil
	}); err != nil {
		return mo.Err[domain.Label](err)
	}
	return mo.Ok(out)
}

func (s *LabelService) ListLabels(ctx context.Context, actor coreports.UserID, tenantID coreports.TenantID, page, pageSize int) mo.Result[ports.LabelPage] {
	access, err := s.auth.Require(ctx, actor, tenantID, coreports.PermissionResourcesRead)
	if err != nil {
		return mo.Err[ports.LabelPage](err)
	}
	page, pageSize = pagination.Normalize(page, pageSize)
	var out ports.LabelPage
	if err := s.uow.UnitOfWork(ctx, func(txCtx context.Context) error {
		txCtx, err := helpers.BindTenant(txCtx, s.uow, access)
		if err != nil {
			return err
		}
		count, err := s.repo.CountLabels(txCtx, access.TenantID)
		if err != nil {
			return err
		}
		start, end := pagination.Bounds(count, page, pageSize)
		items := []domain.Label{}
		if start < end {
			items, err = s.repo.ListLabels(txCtx, access.TenantID, start, pageSize)
			if err != nil {
				return err
			}
		}
		out = ports.LabelPage{Items: items, Count: count}
		return nil
	}); err != nil {
		return mo.Err[ports.LabelPage](err)
	}
	return mo.Ok(out)
}

func (s *LabelService) RenameLabel(ctx context.Context, actor coreports.UserID, tenantID coreports.TenantID, labelID, name string) mo.Result[domain.Label] {
	access, err := s.auth.Require(ctx, actor, tenantID, coreports.PermissionResourcesWrite)
	if err != nil {
		return mo.Err[domain.Label](err)
	}
	labelID, valid := domain.NormalizeResourceID(labelID)
	if !valid {
		return mo.Err[domain.Label](errInvalidLabelID)
	}
	name, err = domain.NormalizeLabelName(name)
	if err != nil {
		return mo.Err[domain.Label](errInvalidLabelName.Wrap(err))
	}
	var out domain.Label
	if err := s.uow.UnitOfWork(ctx, func(txCtx context.Context) error {
		txCtx, err := helpers.BindTenant(txCtx, s.uow, access)
		if err != nil {
			return err
		}
		record, err := s.repo.RenameLabel(txCtx, access.TenantID, labelID, name)
		if err != nil {
			return err
		}
		out = record
		return nil
	}); err != nil {
		return mo.Err[domain.Label](err)
	}
	return mo.Ok(out)
}

func (s *LabelService) DeleteLabel(ctx context.Context, actor coreports.UserID, tenantID coreports.TenantID, labelID string) mo.Result[struct{}] {
	access, err := s.auth.Require(ctx, actor, tenantID, coreports.PermissionResourcesWrite)
	if err != nil {
		return mo.Err[struct{}](err)
	}
	labelID, valid := domain.NormalizeResourceID(labelID)
	if !valid {
		return mo.Err[struct{}](errInvalidLabelID)
	}
	if err := s.uow.UnitOfWork(ctx, func(txCtx context.Context) error {
		txCtx, err := helpers.BindTenant(txCtx, s.uow, access)
		if err != nil {
			return err
		}
		return s.repo.DeleteLabel(txCtx, access.TenantID, labelID)
	}); err != nil {
		return mo.Err[struct{}](err)
	}
	return mo.Ok(struct{}{})
}

func (s *LabelService) AttachTodoLabel(ctx context.Context, actor coreports.UserID, tenantID coreports.TenantID, todoID, labelID string) mo.Result[struct{}] {
	return s.changeTodoLabel(ctx, actor, tenantID, todoID, labelID, s.repo.AttachTodoLabel)
}

func (s *LabelService) RemoveTodoLabel(ctx context.Context, actor coreports.UserID, tenantID coreports.TenantID, todoID, labelID string) mo.Result[struct{}] {
	return s.changeTodoLabel(ctx, actor, tenantID, todoID, labelID, s.repo.RemoveTodoLabel)
}

func (s *LabelService) changeTodoLabel(
	ctx context.Context,
	actor coreports.UserID,
	tenantID coreports.TenantID,
	todoID, labelID string,
	change func(context.Context, coreports.TenantID, string, string) error,
) mo.Result[struct{}] {
	access, err := s.auth.Require(ctx, actor, tenantID, coreports.PermissionResourcesWrite)
	if err != nil {
		return mo.Err[struct{}](err)
	}
	todoID, valid := domain.NormalizeResourceID(todoID)
	if !valid {
		return mo.Err[struct{}](errInvalidID)
	}
	labelID, valid = domain.NormalizeResourceID(labelID)
	if !valid {
		return mo.Err[struct{}](errInvalidLabelID)
	}
	if err := s.uow.UnitOfWork(ctx, func(txCtx context.Context) error {
		txCtx, err := helpers.BindTenant(txCtx, s.uow, access)
		if err != nil {
			return err
		}
		return mapTodoError(change(txCtx, access.TenantID, todoID, labelID))
	}); err != nil {
		return mo.Err[struct{}](err)
	}
	return mo.Ok(struct{}{})
}
