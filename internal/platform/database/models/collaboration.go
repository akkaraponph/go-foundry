package models

import "time"

type Invitation struct {
	ID            string    `gorm:"primaryKey;type:text"`
	TenantID      string    `gorm:"not null"`
	InvitedUserID string    `gorm:"not null"`
	InviterID     string    `gorm:"not null"`
	Role          string    `gorm:"not null"`
	Status        string    `gorm:"not null"`
	CreatedAt     time.Time `gorm:"not null;autoCreateTime:false"`
	ExpiresAt     time.Time `gorm:"not null"`
}

type Notification struct {
	ID          string    `gorm:"primaryKey;type:text"`
	RecipientID string    `gorm:"not null"`
	TenantID    string    `gorm:"not null"`
	Type        string    `gorm:"not null"`
	EventID     string    `gorm:"not null"`
	ResourceID  string    `gorm:"not null"`
	CreatedAt   time.Time `gorm:"not null;autoCreateTime:false"`
	ReadAt      *time.Time
}

type TodoActivity struct {
	ID        string `gorm:"primaryKey;type:text"`
	TenantID  string `gorm:"not null"`
	TodoID    string `gorm:"not null"`
	ActorID   string `gorm:"not null"`
	Kind      string `gorm:"not null"`
	Body      string `gorm:"not null"`
	NextID    *string
	CreatedAt time.Time `gorm:"not null;autoCreateTime:false"`
}

type TodoView struct {
	ID        string    `gorm:"primaryKey;type:text"`
	TenantID  string    `gorm:"not null"`
	CreatorID string    `gorm:"not null"`
	Name      string    `gorm:"not null"`
	Shared    bool      `gorm:"not null"`
	Filters   string    `gorm:"type:jsonb;not null"`
	CreatedAt time.Time `gorm:"not null;autoCreateTime:false"`
}
