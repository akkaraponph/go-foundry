package domain

import (
	"errors"
	"net/url"
	"strings"
	"time"
)

var ErrItemNotFound = errors.New("reading list item not found")

var (
	ErrInvalidItem   = errors.New("invalid reading list item")
	ErrInvalidItemID = errors.New("invalid reading list item id")
)

// Item represents a saved link and its reading state.
type Item struct {
	ID        string
	Title     string
	URL       string
	Read      bool
	CreatedAt time.Time
}

// NewItem validates and normalizes a saved link and its reading state.
func NewItem(id string, title, link string, read bool, createdAt time.Time) (Item, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return Item{}, ErrInvalidItemID
	}
	title = strings.TrimSpace(title)
	link = strings.TrimSpace(link)
	parsed, err := url.Parse(link)
	if title == "" || err != nil || parsed.Hostname() == "" ||
		(parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.User != nil {
		return Item{}, ErrInvalidItem
	}
	return Item{ID: id, Title: title, URL: link, Read: read, CreatedAt: createdAt.UTC()}, nil
}
