package models

import "time"

// Todo stores a task and its completion state. Description may be empty.
type Todo struct {
	ID          string    `gorm:"primaryKey;type:text;check:chk_todos_id,btrim(id) <> ''"`
	Title       string    `gorm:"type:text;not null;check:chk_todos_title,btrim(title) <> ''"`
	Description string    `gorm:"type:text;not null;default:''"`
	Completed   bool      `gorm:"not null;default:false"`
	CreatedAt   time.Time `gorm:"type:timestamptz;not null;autoCreateTime:false"`
}

// TableName returns the table that stores todos.
func (Todo) TableName() string { return "todos" }
