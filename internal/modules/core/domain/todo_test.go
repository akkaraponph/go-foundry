package domain

import (
	"errors"
	"testing"
	"time"
)

func TestNewTodoPreservesNilAssignmentAndDueDate(t *testing.T) {
	now := time.Date(2026, 12, 7, 10, 0, 0, 0, time.FixedZone("UTC+7", 7*3600))
	todo, err := NewTodo(" td-1 ", " Buy milk ", " 2% ", false, now)
	if err != nil {
		t.Fatalf("NewTodo: %v", err)
	}
	if todo.ID != "td-1" || todo.Title != "Buy milk" || todo.Description != "2%" || todo.Completed {
		t.Fatalf("unexpected todo: %+v", todo)
	}
	if todo.AssigneeID != nil || todo.DueAt != nil {
		t.Fatalf("expected nil AssigneeID and DueAt, got assignee=%v due=%v", todo.AssigneeID, todo.DueAt)
	}
	if todo.CreatedAt.Location() != time.UTC || !todo.CreatedAt.Equal(now) {
		t.Fatalf("CreatedAt = %v, want UTC equivalent of %v", todo.CreatedAt, now)
	}
}

func TestNewTodoWithDetailsNormalizesAndClonesFields(t *testing.T) {
	now := time.Date(2026, 12, 7, 10, 0, 0, 0, time.UTC)
	assignee := "  u-member  "
	due := time.Date(2026, 12, 31, 18, 30, 0, 0, time.FixedZone("UTC+7", 7*3600))

	todo, err := NewTodoWithDetails("td-2", "Ship feature", "details", true, &assignee, &due, now)
	if err != nil {
		t.Fatalf("NewTodoWithDetails: %v", err)
	}
	// Mutating inputs after construction must not affect the domain entity.
	assignee = "mutated"
	due = due.Add(24 * time.Hour)

	if todo.AssigneeID == nil || *todo.AssigneeID != "u-member" {
		t.Fatalf("AssigneeID = %v, want u-member", todo.AssigneeID)
	}
	wantDue := time.Date(2026, 12, 31, 11, 30, 0, 0, time.UTC)
	if todo.DueAt == nil || !todo.DueAt.Equal(wantDue) || todo.DueAt.Location() != time.UTC {
		t.Fatalf("DueAt = %v, want %v UTC", todo.DueAt, wantDue)
	}
}

func TestNewTodoWithDetailsRejectsBlankAssignee(t *testing.T) {
	blank := "   "
	if _, err := NewTodoWithDetails("td-3", "Task", "", false, &blank, nil, time.Now()); !errors.Is(err, ErrInvalidTodoAssignee) {
		t.Fatalf("error = %v, want ErrInvalidTodoAssignee", err)
	}
}
