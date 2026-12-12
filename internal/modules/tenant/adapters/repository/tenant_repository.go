package repository

import (
	"context"
	"errors"

	domain "go-foundry/internal/modules/tenant/domain"
	"go-foundry/internal/platform/database"
	"go-foundry/internal/platform/database/models"
	"go-foundry/internal/platform/database/store"
	apperrors "go-foundry/internal/shared/errors"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// WorkspaceRepository implements control-plane workspace and membership queries in PostgreSQL.
// It resolves its connection from uow's handle, so it always joins the
// transaction uow.UnitOfWork opened.
type WorkspaceRepository struct {
	uow *store.UnitOfWork
}

// NewWorkspaceRepository constructs a PostgreSQL control-plane repository bound to
// uow's database handle.
func NewWorkspaceRepository(uow *store.UnitOfWork) *WorkspaceRepository {
	return &WorkspaceRepository{uow: uow}
}

func (r *WorkspaceRepository) UserExists(ctx context.Context, userID domain.UserID) (bool, error) {
	conn, _, err := store.Work(ctx, r.uow.DB())
	if err != nil {
		return false, err
	}

	var count int64
	if err := conn.Raw("SELECT count(*) FROM users WHERE id = ?", string(userID)).Scan(&count).Error; err != nil {
		return false, database.ClassifyError(ctx, err)
	}
	return count > 0, nil
}

func (r *WorkspaceRepository) CreateWorkspace(ctx context.Context, ws domain.Workspace, owner domain.Membership) error {
	conn, inTx, err := store.Work(ctx, r.uow.DB())
	if err != nil {
		return err
	}
	if !inTx {
		return store.ErrMissingControlTx
	}
	tenantModel := models.Tenant{
		ID:        string(ws.ID),
		Name:      ws.Name,
		Status:    string(ws.Status),
		CreatedAt: ws.CreatedAt,
	}
	if err := conn.Create(&tenantModel).Error; err != nil {
		return database.ClassifyError(ctx, err)
	}
	memberModel := models.TenantMembership{
		TenantID:  string(owner.TenantID),
		UserID:    string(owner.UserID),
		Role:      string(owner.Role),
		Status:    string(owner.Status),
		CreatedAt: owner.CreatedAt,
	}
	if err := conn.Create(&memberModel).Error; err != nil {
		return database.ClassifyError(ctx, err)
	}
	return nil
}

func (r *WorkspaceRepository) GetWorkspace(ctx context.Context, tenantID domain.TenantID) (domain.Workspace, bool, error) {
	conn, _, err := store.Work(ctx, r.uow.DB())
	if err != nil {
		return domain.Workspace{}, false, err
	}
	var row models.Tenant
	if err := conn.Where("id = ?", string(tenantID)).Take(&row).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return domain.Workspace{}, false, nil
		}
		return domain.Workspace{}, false, database.ClassifyError(ctx, err)
	}
	return toDomainWorkspace(row), true, nil
}

func (r *WorkspaceRepository) LockWorkspace(ctx context.Context, tenantID domain.TenantID) (domain.Workspace, bool, error) {
	conn, inTx, err := store.Work(ctx, r.uow.DB())
	if err != nil {
		return domain.Workspace{}, false, err
	}
	if !inTx {
		return domain.Workspace{}, false, store.ErrMissingControlTx
	}
	var row models.Tenant
	if err := conn.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ?", string(tenantID)).Take(&row).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return domain.Workspace{}, false, nil
		}
		return domain.Workspace{}, false, database.ClassifyError(ctx, err)
	}
	return toDomainWorkspace(row), true, nil
}

func (r *WorkspaceRepository) GetMembership(ctx context.Context, tenantID domain.TenantID, userID domain.UserID) (domain.Membership, bool, error) {
	conn, _, err := store.Work(ctx, r.uow.DB())
	if err != nil {
		return domain.Membership{}, false, err
	}
	var row models.TenantMembership
	if err := conn.Where("tenant_id = ? AND user_id = ?", string(tenantID), string(userID)).Take(&row).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return domain.Membership{}, false, nil
		}
		return domain.Membership{}, false, database.ClassifyError(ctx, err)
	}
	return toDomainMembership(row), true, nil
}

func (r *WorkspaceRepository) SaveMembership(ctx context.Context, membership domain.Membership) error {
	conn, inTx, err := store.Work(ctx, r.uow.DB())
	if err != nil {
		return err
	}
	if !inTx {
		return store.ErrMissingControlTx
	}
	row := models.TenantMembership{
		TenantID:  string(membership.TenantID),
		UserID:    string(membership.UserID),
		Role:      string(membership.Role),
		Status:    string(membership.Status),
		CreatedAt: membership.CreatedAt,
	}
	err = conn.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "tenant_id"}, {Name: "user_id"}},
		DoUpdates: clause.AssignmentColumns([]string{"role", "status"}),
	}).Create(&row).Error
	if err != nil {
		return database.ClassifyError(ctx, err)
	}
	return nil
}

func (r *WorkspaceRepository) UpdateMembershipRole(ctx context.Context, tenantID domain.TenantID, userID domain.UserID, role domain.Role) (domain.Membership, error) {
	conn, inTx, err := store.Work(ctx, r.uow.DB())
	if err != nil {
		return domain.Membership{}, err
	}
	if !inTx {
		return domain.Membership{}, store.ErrMissingControlTx
	}
	res := conn.Model(&models.TenantMembership{}).
		Where("tenant_id = ? AND user_id = ? AND status = 'active'", string(tenantID), string(userID)).
		Updates(map[string]any{"role": string(role)})
	if res.Error != nil {
		return domain.Membership{}, database.ClassifyError(ctx, res.Error)
	}
	if res.RowsAffected == 0 {
		return domain.Membership{}, domain.ErrMemberNotFound
	}
	updated, found, err := r.GetMembership(ctx, tenantID, userID)
	if err != nil {
		return domain.Membership{}, err
	}
	if !found {
		return domain.Membership{}, domain.ErrMemberNotFound
	}
	return updated, nil
}

func (r *WorkspaceRepository) DeactivateMembership(ctx context.Context, tenantID domain.TenantID, userID domain.UserID) error {
	conn, inTx, err := store.Work(ctx, r.uow.DB())
	if err != nil {
		return err
	}
	if !inTx {
		return store.ErrMissingControlTx
	}
	res := conn.Model(&models.TenantMembership{}).
		Where("tenant_id = ? AND user_id = ? AND status = 'active'", string(tenantID), string(userID)).
		Updates(map[string]any{"status": string(domain.StatusInactive)})
	if res.Error != nil {
		return database.ClassifyError(ctx, res.Error)
	}
	if res.RowsAffected == 0 {
		return domain.ErrMemberNotFound
	}
	// A removed member cannot reuse an outstanding invitation after a
	// direct add, or leave pending grants that revive on reactivation.
	err = conn.Model(&models.Invitation{}).
		Where("tenant_id=? AND status='pending' AND (inviter_id=? OR invited_user_id=?)", tenantID, userID, userID).
		Update("status", gorm.Expr("CASE WHEN expires_at <= clock_timestamp() THEN 'expired' ELSE 'revoked' END")).Error
	return database.ClassifyError(ctx, err)
}

func (r *WorkspaceRepository) SwapOwnership(ctx context.Context, tenantID domain.TenantID, previousOwnerID, newOwnerID domain.UserID) error {
	conn, inTx, err := store.Work(ctx, r.uow.DB())
	if err != nil {
		return err
	}
	if !inTx {
		return store.ErrMissingControlTx
	}
	// Demote the previous owner first so idx_tenant_memberships_active_owner
	// is satisfied after every statement inside the locked transaction.
	demote := conn.Model(&models.TenantMembership{}).
		Where("tenant_id = ? AND user_id = ? AND role = 'owner' AND status = 'active'", string(tenantID), string(previousOwnerID)).
		Updates(map[string]any{"role": string(domain.RoleAdmin)})
	if demote.Error != nil {
		return database.ClassifyError(ctx, demote.Error)
	}
	if demote.RowsAffected != 1 {
		return apperrors.Conflict("workspace.owner_changed", "workspace owner state changed")
	}

	promote := conn.Model(&models.TenantMembership{}).
		Where("tenant_id = ? AND user_id = ? AND status = 'active'", string(tenantID), string(newOwnerID)).
		Updates(map[string]any{"role": string(domain.RoleOwner)})
	if promote.Error != nil {
		return database.ClassifyError(ctx, promote.Error)
	}
	if promote.RowsAffected != 1 {
		return domain.ErrMemberNotFound
	}
	return nil
}

func (r *WorkspaceRepository) ListCallerWorkspaces(ctx context.Context, userID domain.UserID, page, pageSize int) ([]domain.WorkspaceMembership, error) {
	conn, _, err := store.Work(ctx, r.uow.DB())
	if err != nil {
		return nil, err
	}
	offset := (page - 1) * pageSize
	rows, err := conn.Raw(`
		SELECT t.id, t.name, t.status, t.created_at, tm.role
		FROM tenants t
		JOIN tenant_memberships tm ON tm.tenant_id = t.id
		WHERE tm.user_id = ?
		  AND tm.status = 'active'
		  AND t.status = 'active'
		ORDER BY t.id ASC
		LIMIT ? OFFSET ?
	`, string(userID), pageSize, offset).Rows()
	if err != nil {
		return nil, database.ClassifyError(ctx, err)
	}
	defer rows.Close()

	result := make([]domain.WorkspaceMembership, 0)
	for rows.Next() {
		var (
			ws   models.Tenant
			role string
		)
		if err := rows.Scan(&ws.ID, &ws.Name, &ws.Status, &ws.CreatedAt, &role); err != nil {
			return nil, database.ClassifyError(ctx, err)
		}
		result = append(result, domain.WorkspaceMembership{
			Workspace: toDomainWorkspace(ws),
			Role:      domain.Role(role),
		})
	}
	if err := rows.Err(); err != nil {
		return nil, database.ClassifyError(ctx, err)
	}
	return result, nil
}

func (r *WorkspaceRepository) CountCallerWorkspaces(ctx context.Context, userID domain.UserID) (int, error) {
	conn, _, err := store.Work(ctx, r.uow.DB())
	if err != nil {
		return 0, err
	}
	var count int64
	if err := conn.Raw(`
		SELECT count(*)
		FROM tenants t
		JOIN tenant_memberships tm ON tm.tenant_id = t.id
		WHERE tm.user_id = ?
		  AND tm.status = 'active'
		  AND t.status = 'active'
	`, string(userID)).Scan(&count).Error; err != nil {
		return 0, database.ClassifyError(ctx, err)
	}
	return int(count), nil
}

func (r *WorkspaceRepository) ListActiveMembers(ctx context.Context, tenantID domain.TenantID, page, pageSize int) ([]domain.Membership, error) {
	conn, _, err := store.Work(ctx, r.uow.DB())
	if err != nil {
		return nil, err
	}
	offset := (page - 1) * pageSize
	var rows []models.TenantMembership
	if err := conn.
		Select("tenant_id", "user_id", "role", "status", "created_at").
		Where("tenant_id = ? AND status = 'active'", string(tenantID)).
		Order("user_id ASC").
		Limit(pageSize).
		Offset(offset).
		Find(&rows).Error; err != nil {
		return nil, database.ClassifyError(ctx, err)
	}
	result := make([]domain.Membership, 0, len(rows))
	for _, row := range rows {
		result = append(result, toDomainMembership(row))
	}
	return result, nil
}

func (r *WorkspaceRepository) CountActiveMembers(ctx context.Context, tenantID domain.TenantID) (int, error) {
	conn, _, err := store.Work(ctx, r.uow.DB())
	if err != nil {
		return 0, err
	}
	var count int64
	if err := conn.Model(&models.TenantMembership{}).
		Where("tenant_id = ? AND status = 'active'", string(tenantID)).
		Count(&count).Error; err != nil {
		return 0, database.ClassifyError(ctx, err)
	}
	return int(count), nil
}

func toDomainWorkspace(row models.Tenant) domain.Workspace {
	return domain.Workspace{
		ID:        domain.TenantID(row.ID),
		Name:      row.Name,
		Status:    domain.Status(row.Status),
		CreatedAt: row.CreatedAt.UTC(),
	}
}

func toDomainMembership(row models.TenantMembership) domain.Membership {
	return domain.Membership{
		TenantID:  domain.TenantID(row.TenantID),
		UserID:    domain.UserID(row.UserID),
		Role:      domain.Role(row.Role),
		Status:    domain.Status(row.Status),
		CreatedAt: row.CreatedAt.UTC(),
	}
}
