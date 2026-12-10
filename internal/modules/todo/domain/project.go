package domain

import (
	"errors"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	MaxProjectNameLength = 200
	MaxDescriptionLength = 2000
)

type ProjectStatus string

const (
	ProjectActive   ProjectStatus = "active"
	ProjectArchived ProjectStatus = "archived"
)

var (
	ErrInvalidProjectName    = errors.New("project name must contain 1 to 200 characters after trimming")
	ErrInvalidMilestoneTitle = errors.New("milestone title must contain 1 to 200 characters after trimming")
	ErrInvalidDescription    = errors.New("description must contain at most 2000 characters after trimming")
	ErrInvalidProjectStatus  = errors.New("project status must be active or archived")
)

// Project groups todos and milestones within one workspace.
type Project struct {
	ID          string
	WorkspaceID string
	Name        string
	Description string
	Status      ProjectStatus
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

type ProjectDetails struct {
	Name        string
	Description string
	Status      ProjectStatus
}

// Normalize accepts an omitted status so the use case can supply the default
// for creation or preserve the status during an update.
func (details ProjectDetails) Normalize() (ProjectDetails, error) {
	details.Name = strings.TrimSpace(details.Name)
	if details.Name == "" || !validText(details.Name, MaxProjectNameLength) {
		return ProjectDetails{}, ErrInvalidProjectName
	}
	details.Description = strings.TrimSpace(details.Description)
	if !validText(details.Description, MaxDescriptionLength) {
		return ProjectDetails{}, ErrInvalidDescription
	}
	if details.Status != "" && details.Status != ProjectActive && details.Status != ProjectArchived {
		return ProjectDetails{}, ErrInvalidProjectStatus
	}
	return details, nil
}

// Milestone is a planned outcome within a workspace project.
type Milestone struct {
	ID          string
	ProjectID   string
	WorkspaceID string
	Title       string
	Description string
	DueAt       *time.Time
	Completed   bool
}

type MilestoneDetails struct {
	Title       string
	Description string
	DueAt       *time.Time
	Completed   bool
}

func (details MilestoneDetails) Normalize() (MilestoneDetails, error) {
	details.Title = strings.TrimSpace(details.Title)
	if details.Title == "" || !validText(details.Title, MaxProjectNameLength) {
		return MilestoneDetails{}, ErrInvalidMilestoneTitle
	}
	details.Description = strings.TrimSpace(details.Description)
	if !validText(details.Description, MaxDescriptionLength) {
		return MilestoneDetails{}, ErrInvalidDescription
	}
	if details.DueAt != nil {
		utc := details.DueAt.UTC()
		details.DueAt = &utc
	}
	return details, nil
}

// NormalizeResourceID validates opaque text IDs accepted for workspace resources.
func NormalizeResourceID(id string) (string, bool) {
	id = strings.TrimSpace(id)
	return id, id != "" && utf8.ValidString(id) && !strings.ContainsRune(id, 0)
}

func validText(value string, maxLength int) bool {
	return utf8.ValidString(value) && !strings.ContainsRune(value, 0) && utf8.RuneCountInString(value) <= maxLength
}
