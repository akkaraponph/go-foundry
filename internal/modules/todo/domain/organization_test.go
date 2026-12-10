package domain

import (
	"errors"
	"strings"
	"testing"
	"time"
)

func TestNormalizeLabelName(t *testing.T) {
	for _, tt := range []struct {
		name, input, want string
	}{
		{"trim Unicode whitespace", "\u2003  Urgent\n", "Urgent"},
		{"exactly 50 characters", strings.Repeat("ก", 50), strings.Repeat("ก", 50)},
		{"whitespace only", "\t\u2003\u00a0", ""},
		{"too long", strings.Repeat("ก", 51), ""},
		{"embedded NUL", "a\x00b", ""},
		{"invalid UTF-8", "\xff", ""},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got, err := NormalizeLabelName(tt.input)
			if got != tt.want || (tt.want == "" && !errors.Is(err, ErrInvalidLabelName)) || (tt.want != "" && err != nil) {
				t.Fatalf("NormalizeLabelName = %q, %v; want %q", got, err, tt.want)
			}
		})
	}
}

func TestNormalizeProjectAndMilestoneDetails(t *testing.T) {
	project, err := (ProjectDetails{Name: " Launch ", Description: " Team beta ", Status: ProjectArchived}).Normalize()
	if err != nil || project.Name != "Launch" || project.Description != "Team beta" || project.Status != ProjectArchived {
		t.Fatalf("project = %+v, %v", project, err)
	}
	for _, tt := range []struct {
		input ProjectDetails
		want  error
	}{
		{ProjectDetails{Name: "\u00a0"}, ErrInvalidProjectName},
		{ProjectDetails{Name: strings.Repeat("ก", 201)}, ErrInvalidProjectName},
		{ProjectDetails{Name: "Launch", Description: strings.Repeat("a", 2001)}, ErrInvalidDescription},
		{ProjectDetails{Name: "Launch", Status: "finished"}, ErrInvalidProjectStatus},
	} {
		if _, err := tt.input.Normalize(); !errors.Is(err, tt.want) {
			t.Errorf("Normalize project error = %v; want %v", err, tt.want)
		}
	}
	due := time.Date(2026, 12, 15, 14, 0, 0, 0, time.FixedZone("UTC+7", 7*60*60))
	milestone, err := (MilestoneDetails{Title: " Beta ", DueAt: &due, Completed: true}).Normalize()
	if err != nil || milestone.Title != "Beta" || !milestone.Completed || milestone.DueAt.Location() != time.UTC || !milestone.DueAt.Equal(due) {
		t.Fatalf("milestone = %+v, %v", milestone, err)
	}
	if _, err := (MilestoneDetails{Title: "\t"}).Normalize(); !errors.Is(err, ErrInvalidMilestoneTitle) {
		t.Fatalf("blank milestone title error = %v", err)
	}
}
