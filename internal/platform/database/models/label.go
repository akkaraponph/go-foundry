package models

import "time"

// Label stores a workspace label. Goose owns name uniqueness and tenant RLS.
type Label struct {
	ID        string    `gorm:"primaryKey;type:text"`
	TenantID  string    `gorm:"type:text;not null"`
	Name      string    `gorm:"type:text;not null"`
	CreatedAt time.Time `gorm:"type:timestamptz;not null;autoCreateTime:false"`
}

func (Label) TableName() string { return "labels" }

// TodoLabel associates a label and todo whose tenant IDs must match.
type TodoLabel struct {
	TenantID string `gorm:"primaryKey;type:text;index:idx_todo_labels_tenant_label_todo,priority:1"`
	TodoID   string `gorm:"primaryKey;type:text;index:idx_todo_labels_tenant_label_todo,priority:3"`
	LabelID  string `gorm:"primaryKey;type:text;index:idx_todo_labels_tenant_label_todo,priority:2"`
}

func (TodoLabel) TableName() string { return "todo_labels" }
