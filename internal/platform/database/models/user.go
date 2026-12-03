package models

import "time"

// User stores a registered user. Emails are unique regardless of case.
type User struct {
	ID        string    `gorm:"primaryKey;type:text;check:chk_users_id,btrim(id) <> ''"`
	Name      string    `gorm:"type:text;not null;check:chk_users_name,btrim(name) <> '' AND char_length(name) <= 100"`
	Email     string    `gorm:"type:text;not null;uniqueIndex:idx_users_email_lower,expression:lower(email);check:chk_users_email,btrim(email) <> '' AND char_length(email) <= 254"`
	CreatedAt time.Time `gorm:"type:timestamptz;not null;autoCreateTime:false"`
}

// TableName returns the table that stores users.
func (User) TableName() string { return "users" }
