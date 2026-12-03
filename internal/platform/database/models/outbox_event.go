package models

import (
	"encoding/json"
	"time"
)

// OutboxEvent is an immutable integration event persisted with its business
// write. The pgstream relay reads this table through logical replication.
type OutboxEvent struct {
	EventID    string          `gorm:"primaryKey;type:text;check:chk_outbox_events_id,btrim(event_id) <> ''"`
	EventType  string          `gorm:"type:text;not null;check:chk_outbox_events_type,event_type = 'user.created.v1'"`
	OccurredAt time.Time       `gorm:"type:timestamptz;not null;autoCreateTime:false"`
	Payload    json.RawMessage `gorm:"type:jsonb;not null;check:chk_outbox_events_payload,jsonb_typeof(payload) = 'object'"`
}

// TableName returns the table that stores immutable integration events.
func (OutboxEvent) TableName() string { return "outbox_events" }
