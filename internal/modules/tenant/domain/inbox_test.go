package domain

import (
	"testing"
	"time"
)

func TestInvitationDeadline(t *testing.T) {
	i := Invitation{Status: "pending", ExpiresAt: time.Unix(1, 0).Add(InvitationLifetime)}
	if i.EffectiveStatus(time.Unix(604800, 0)) != "pending" || i.EffectiveStatus(time.Unix(604801, 0)) != "expired" {
		t.Fatal("seven day exclusive deadline")
	}
	i.Status = "accepted"
	if i.EffectiveStatus(i.ExpiresAt) != "accepted" {
		t.Fatal("terminal status changed")
	}
}
