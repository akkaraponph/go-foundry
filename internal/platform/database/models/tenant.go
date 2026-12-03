package models

import "time"

// Tenant stores a workspace boundary.
type Tenant struct {
	ID        string    `gorm:"primaryKey;type:text;check:chk_tenants_id,btrim(id) <> ''"`
	Name      string    `gorm:"type:text;not null;check:chk_tenants_name,btrim(name) <> '' AND char_length(name) <= 100"`
	Status    string    `gorm:"type:text;not null;check:chk_tenants_status,status IN ('active', 'inactive')"`
	CreatedAt time.Time `gorm:"type:timestamptz;not null;autoCreateTime:false"`
}

// TableName returns the table that stores tenants.
func (Tenant) TableName() string { return "tenants" }

// TenantMembership links a global user to a workspace with a single role.
type TenantMembership struct {
	TenantID  string    `gorm:"column:tenant_id;primaryKey;type:text;check:chk_tenant_memberships_tenant_id,btrim(tenant_id) <> ''"`
	UserID    string    `gorm:"column:user_id;primaryKey;type:text;check:chk_tenant_memberships_user_id,btrim(user_id) <> ''"`
	Role      string    `gorm:"type:text;not null;check:chk_tenant_memberships_role,role IN ('owner', 'admin', 'member')"`
	Status    string    `gorm:"type:text;not null;check:chk_tenant_memberships_status,status IN ('active', 'inactive')"`
	CreatedAt time.Time `gorm:"type:timestamptz;not null;autoCreateTime:false"`
}

// TableName returns the table that stores workspace memberships.
func (TenantMembership) TableName() string { return "tenant_memberships" }
