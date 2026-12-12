package domain

import (
	"testing"
	"time"
)

func TestRecurrenceCalendar(t *testing.T) {
	for _, tc := range []struct {
		frequency, start, want string
		interval               int
	}{
		{"daily", "2024-02-28", "2024-03-01", 2},
		{"weekly", "2024-12-25", "2025-01-08", 2},
		{"monthly", "2024-01-31", "2024-02-29", 1},
		{"monthly", "2025-01-31", "2025-02-28", 1},
		{"monthly", "2025-02-28", "2025-03-28", 1},
		{"monthly", "2025-12-31", "2026-02-28", 2},
	} {
		due, err := time.Parse(time.RFC3339, tc.start+"T13:45:00Z")
		if err != nil {
			t.Fatal(err)
		}
		rule := Recurrence{tc.frequency, tc.interval, &tc.want}
		next, ok := rule.Next(due)
		if rule.Validate(&due) != nil || !ok || next.Format(time.RFC3339) != tc.want+"T13:45:00Z" {
			t.Fatalf("%+v: %v", tc, next)
		}
		rule.EndsOn = &tc.start
		if _, ok = rule.Next(due); ok {
			t.Fatal("generated past end date")
		}
	}
}

func TestInvalidRecurrence(t *testing.T) {
	due := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	bad, early := "2026-02-29", "2025-12-31"
	for _, r := range []Recurrence{{"yearly", 1, nil}, {"daily", 0, nil}, {"monthly", 366, nil}, {"weekly", 1, &bad}, {"weekly", 1, &early}} {
		if r.Validate(&due) == nil {
			t.Fatalf("accepted %+v", r)
		}
	}
	if (&Recurrence{Frequency: "daily", Interval: 1}).Validate(nil) == nil {
		t.Fatal("accepted missing due date")
	}
}
