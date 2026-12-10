package models

import "time"

// Project stores a workspace-scoped todo grouping.
type Project struct {
	ID          string    `gorm:"primaryKey;type:text"`
	TenantID    string    `gorm:"type:text;not null"`
	Name        string    `gorm:"type:text;not null"`
	Description string    `gorm:"type:text;not null;default:''"`
	Status      string    `gorm:"type:text;not null;default:active"`
	CreatedAt   time.Time `gorm:"type:timestamptz;not null;autoCreateTime:false"`
	UpdatedAt   time.Time `gorm:"type:timestamptz;not null;autoUpdateTime:false"`
}

func (Project) TableName() string { return "projects" }

// Milestone is scoped by both workspace and project.
type Milestone struct {
	ID          string     `gorm:"primaryKey;type:text"`
	TenantID    string     `gorm:"type:text;not null"`
	ProjectID   string     `gorm:"type:text;not null"`
	Title       string     `gorm:"type:text;not null"`
	Description string     `gorm:"type:text;not null;default:''"`
	DueAt       *time.Time `gorm:"type:timestamptz"`
	Completed   bool       `gorm:"not null;default:false"`
}

func (Milestone) TableName() string { return "milestones" }
