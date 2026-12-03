package dto_test

import (
	"encoding/json"
	"testing"
	"time"

	"golang-hexagonal-base/internal/modules/tenant/adapters/handlers/dto"
	domain "golang-hexagonal-base/internal/modules/tenant/domain"
)

func TestWorkspaceFromDomainMapsFieldsAndJSONNames(t *testing.T) {
	at := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	got := dto.WorkspaceFromDomain(domain.WorkspaceMembership{
		Workspace: domain.Workspace{ID: "t-1", Name: "Acme", Status: domain.StatusActive, CreatedAt: at},
		Role:      domain.RoleAdmin,
	})
	raw, err := json.Marshal(got)
	if err != nil {
		t.Fatal(err)
	}
	want := `{"id":"t-1","name":"Acme","status":"active","role":"admin","created_at":"2026-01-02T03:04:05Z"}`
	if string(raw) != want {
		t.Fatalf("json = %s, want %s", raw, want)
	}
}

func TestMemberFromDomainMapsFieldsAndJSONNames(t *testing.T) {
	at := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	got := dto.MemberFromDomain(domain.Membership{UserID: "u-1", Role: domain.RoleOwner, Status: domain.StatusActive, CreatedAt: at})
	raw, err := json.Marshal(got)
	if err != nil {
		t.Fatal(err)
	}
	want := `{"user_id":"u-1","role":"owner","status":"active","created_at":"2026-01-02T03:04:05Z"}`
	if string(raw) != want {
		t.Fatalf("json = %s, want %s", raw, want)
	}
}

func TestRequestsDistinguishOmittedFromEmpty(t *testing.T) {
	var omitted, empty dto.CreateWorkspaceRequest
	if err := json.Unmarshal([]byte(`{}`), &omitted); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal([]byte(`{"name":""}`), &empty); err != nil {
		t.Fatal(err)
	}
	if omitted.Name != nil || empty.Name == nil || *empty.Name != "" {
		t.Fatalf("omitted=%v empty=%v, want nil and pointer to empty string", omitted.Name, empty.Name)
	}
}
