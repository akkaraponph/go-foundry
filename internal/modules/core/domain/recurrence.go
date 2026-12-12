package domain

import (
	"time"

	apperrors "go-foundry/internal/shared/errors"
)

var ErrRecurrence = apperrors.Invalid("todo.recurrence", "invalid recurrence or missing due date")

type Recurrence struct {
	Frequency string
	Interval  int
	EndsOn    *string
}

func (r *Recurrence) Validate(due *time.Time) error {
	if r == nil {
		return nil
	}
	if due == nil || due.UTC().Year() < 1 || due.UTC().Year() > 9999 || r.Interval < 1 || r.Interval > 365 {
		return ErrRecurrence
	}
	switch r.Frequency {
	case "daily", "weekly", "monthly":
	default:
		return ErrRecurrence
	}
	if r.EndsOn != nil {
		if _, err := time.Parse(time.DateOnly, *r.EndsOn); err != nil || *r.EndsOn < due.UTC().Format(time.DateOnly) {
			return ErrRecurrence
		}
	}
	return nil
}

// Next advances a validated rule from this occurrence, clamping to the
// target month's final day before adding the day offset.
func (r Recurrence) Next(due time.Time) (time.Time, bool) {
	d := due.UTC()
	var next time.Time
	switch r.Frequency {
	case "daily":
		next = d.AddDate(0, 0, r.Interval)
	case "weekly":
		next = d.AddDate(0, 0, 7*r.Interval)
	case "monthly":
		first := d.AddDate(0, r.Interval, 1-d.Day())
		last := first.AddDate(0, 1, -1).Day()
		next = first.AddDate(0, 0, min(d.Day(), last)-1)
	default:
		return time.Time{}, false
	}
	return next, next.Year() <= 9999 && (r.EndsOn == nil || next.Format(time.DateOnly) <= *r.EndsOn)
}
