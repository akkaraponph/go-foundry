package dto

import (
	"encoding/json"
	"testing"
)

func TestViewFilters(t *testing.T) {
	for _, raw := range []string{`{"sort":"title; DROP TABLE todos"}`, `{"search":null}`, `{"page":2}`, `{"completed":"true"}`, `{"unassigned":true,"assignee_id":"a"}`, `{"due_before":"bad"}`, `{"label_id":" "}`} {
		var f Filters
		if json.Unmarshal([]byte(raw), &f) == nil {
			t.Fatalf("accepted %s", raw)
		}
	}
	var f Filters
	if e := json.Unmarshal([]byte(`{"completed":false,"search":"%_","sort":"-due_at"}`), &f); e != nil || f.Completed == nil || *f.Completed {
		t.Fatalf("%+v %v", f, e)
	}
}
