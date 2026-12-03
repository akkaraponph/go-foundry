package models

import "time"

// ReadingListItem stores a saved http or https link and its reading state.
// TenantID remains nullable in the model declaration for expansion; Goose
// finalizes NOT NULL, the tenant foreign key, composite index, and RLS.
type ReadingListItem struct {
	ID        string    `gorm:"primaryKey;type:text;check:chk_reading_list_items_id,btrim(id) <> ''"`
	TenantID  *string   `gorm:"column:tenant_id;type:text"`
	Title     string    `gorm:"type:text;not null;check:chk_reading_list_items_title,btrim(title) <> ''"`
	URL       string    `gorm:"column:url;type:text;not null;check:chk_reading_list_items_url,url ~* '^https?://[^/?#@]+([/?#]|$)'"`
	Read      bool      `gorm:"not null;default:false"`
	CreatedAt time.Time `gorm:"type:timestamptz;not null;autoCreateTime:false"`
}

// TableName returns the table that stores reading list items.
func (ReadingListItem) TableName() string { return "reading_list_items" }
