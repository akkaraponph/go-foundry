package dto

import (
	"encoding/json"
	"errors"
	"strings"
	"time"

	httputils "go-foundry/internal/adapters/http/utils"
	"go-foundry/internal/modules/todo/ports"
)

type ViewRequest struct {
	Name    string               `json:"name"`
	Shared  httputils.StrictBool `json:"shared"`
	Filters *Filters             `json:"filters"`
}

type Filters ports.TodoFilter

func (f *Filters) UnmarshalJSON(data []byte) error {
	var fields map[string]json.RawMessage
	if e := json.Unmarshal(data, &fields); e != nil {
		return e
	}
	invalid := errors.New("invalid view filter")
	for k, v := range fields {
		switch k {
		case "label_id", "project_id", "milestone_id", "assignee_id", "search", "sort", "due_before", "due_after":
			var text string
			if json.Unmarshal(v, &text) != nil || strings.TrimSpace(text) == "" || strings.ContainsRune(text, 0) {
				return invalid
			}
		case "unassigned", "completed", "has_due_date":
			if string(v) != "true" && string(v) != "false" {
				return invalid
			}
		default:
			return invalid
		}
	}
	var parsed ports.TodoFilter
	if e := json.Unmarshal(data, &parsed); e != nil {
		return e
	}
	if !parsed.ValidSearchSort() || !parsed.ValidCombination() {
		return invalid
	}
	*f = Filters(parsed)
	return nil
}

type View struct {
	ID        string    `json:"id"`
	CreatorID string    `json:"creator_id"`
	Name      string    `json:"name"`
	Shared    bool      `json:"shared"`
	Filters   Filters   `json:"filters"`
	CreatedAt time.Time `json:"created_at"`
}

func ViewFrom(v ports.View) View {
	return View{v.ID, v.CreatorID, v.Name, v.Shared, Filters(v.Filters), v.CreatedAt}
}
