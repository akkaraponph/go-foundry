package models

import "time"

// JournalEntry stores a personal journal entry.
// TenantID remains nullable in the model declaration for expansion; Goose
// finalizes NOT NULL, the tenant foreign key, composite index, and RLS.
type JournalEntry struct {
	ID        string    `gorm:"primaryKey;type:text;check:chk_journal_entries_id,btrim(id) <> ''"`
	TenantID  *string   `gorm:"column:tenant_id;type:text"`
	Title     string    `gorm:"type:text;not null;check:chk_journal_entries_title,btrim(title) <> ''"`
	Body      string    `gorm:"type:text;not null;check:chk_journal_entries_body,btrim(body) <> ''"`
	CreatedAt time.Time `gorm:"type:timestamptz;not null;autoCreateTime:false"`
}

// TableName returns the table that stores journal entries.
func (JournalEntry) TableName() string { return "journal_entries" }
