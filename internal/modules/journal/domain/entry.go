package domain

import (
	"errors"
	"strings"
	"time"
)

var (
	ErrInvalidEntry   = errors.New("invalid journal entry")
	ErrInvalidEntryID = errors.New("invalid journal entry id")
)

// Entry represents a personal journal entry.
type Entry struct {
	ID        string
	Title     string
	Body      string
	CreatedAt time.Time
}

// NewEntry validates and normalizes a personal journal entry.
func NewEntry(id string, title, body string, createdAt time.Time) (Entry, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return Entry{}, ErrInvalidEntryID
	}
	title = strings.TrimSpace(title)
	body = strings.TrimSpace(body)
	if title == "" || body == "" {
		return Entry{}, ErrInvalidEntry
	}
	return Entry{ID: id, Title: title, Body: body, CreatedAt: createdAt.UTC()}, nil
}
