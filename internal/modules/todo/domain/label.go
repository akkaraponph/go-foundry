package domain

import (
	"errors"
	"strings"
	"time"
	"unicode/utf8"
)

const MaxLabelNameLength = 50

var ErrInvalidLabelName = errors.New("label name must contain 1 to 50 characters after trimming")

// Label is a named workspace resource that can be attached to todos.
type Label struct {
	ID          string
	WorkspaceID string
	Name        string
	CreatedAt   time.Time
}

// NormalizeLabelName preserves the display case and trims Unicode whitespace.
func NormalizeLabelName(name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" || !utf8.ValidString(name) || strings.ContainsRune(name, 0) || utf8.RuneCountInString(name) > MaxLabelNameLength {
		return "", ErrInvalidLabelName
	}
	return name, nil
}
