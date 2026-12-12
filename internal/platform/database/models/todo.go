package models

import "time"

// Todo stores a task and its completion state. Description may be empty.
// TenantID remains nullable in the model declaration for expansion; Goose
// finalizes NOT NULL, the tenant foreign key, composite index, and RLS.
// AssigneeID and DueAt are optional; AutoMigrate manages their columns, check
// constraint, and composite filter indexes.
type Todo struct {
	Frequency          *string
	RecurrenceInterval *int `gorm:"column:recurrence_interval"`
	EndsOn             *string
	ID                 string     `gorm:"primaryKey;type:text;check:chk_todos_id,btrim(id) <> '';index:idx_todos_tenant_assignee_id,priority:3,where:assignee_id IS NOT NULL;index:idx_todos_tenant_completed_id,priority:3;index:idx_todos_tenant_due_at_id,priority:3,where:due_at IS NOT NULL;index:idx_todos_project_milestone,priority:4,where:project_id IS NOT NULL;index:idx_todos_milestone,priority:3,where:milestone_id IS NOT NULL"`
	TenantID           *string    `gorm:"column:tenant_id;type:text;index:idx_todos_tenant_assignee_id,priority:1,where:assignee_id IS NOT NULL;index:idx_todos_tenant_completed_id,priority:1;index:idx_todos_tenant_due_at_id,priority:1,where:due_at IS NOT NULL;index:idx_todos_project_milestone,priority:1,where:project_id IS NOT NULL;index:idx_todos_milestone,priority:1,where:milestone_id IS NOT NULL"`
	Title              string     `gorm:"type:text;not null;check:chk_todos_title,btrim(title) <> ''"`
	Description        string     `gorm:"type:text;not null;default:''"`
	Completed          bool       `gorm:"not null;default:false;index:idx_todos_tenant_completed_id,priority:2"`
	AssigneeID         *string    `gorm:"column:assignee_id;type:text;check:chk_todos_assignee_id,assignee_id IS NULL OR btrim(assignee_id) <> '';index:idx_todos_tenant_assignee_id,priority:2,where:assignee_id IS NOT NULL"`
	DueAt              *time.Time `gorm:"column:due_at;type:timestamptz;index:idx_todos_tenant_due_at_id,priority:2,where:due_at IS NOT NULL"`
	ProjectID          *string    `gorm:"type:text;index:idx_todos_project_milestone,priority:2,where:project_id IS NOT NULL"`
	MilestoneID        *string    `gorm:"type:text;index:idx_todos_project_milestone,priority:3,where:project_id IS NOT NULL;index:idx_todos_milestone,priority:2,where:milestone_id IS NOT NULL"`
	CreatedAt          time.Time  `gorm:"type:timestamptz;not null;autoCreateTime:false"`
}

// TableName returns the table that stores todos.
func (Todo) TableName() string { return "todos" }
