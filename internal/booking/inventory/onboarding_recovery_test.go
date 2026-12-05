package inventory_test

import (
	"crypto/sha256"
	"reflect"
	"testing"
	"time"

	"freeslot.local/app/internal/booking/inventory"
)

func TestPostgresOnboardingRequiresUpcomingAndPreservesArchivedSessions(t *testing.T) {
	f := newFixture(t)
	studio := f.actor.StudioID
	// Start at first onboarding with no preloaded sessions or services.
	f.exec("DELETE FROM booking.original_bookings WHERE session_id=$1", f.fri)
	f.exec("DELETE FROM booking.sessions WHERE studio_id=$1", studio)
	f.exec("DELETE FROM booking.services WHERE studio_id=$1", studio)

	past := time.Now().UTC().Add(-24 * time.Hour).Truncate(time.Second)
	future := past.Add(7 * 24 * time.Hour)
	session := map[string]any{"ref": "class-1", "service_id": "art", "capacity": 3, "price_per_seat_minor": 50000, "deposit_per_seat_minor": 0,
		"starts_at": past, "bookings": []map[string]any{{"ref": "original", "seats": 1}}}
	catalog := map[string]any{"services": []map[string]any{{"service_id": "art", "name": "Роспись"}}, "sessions": []any{session}}
	var profile inventory.StudioProfile
	f.call(f.actor, "PUT", "/studio/onboarding", catalog, 400, nil)
	f.call(f.actor, "GET", "/studio/onboarding", nil, 200, &profile)
	if profile.Configured || profile.HasUpcomingSessions || len(profile.Services) != 0 {
		t.Fatal("past-only catalog left partial data", profile)
	}

	session["starts_at"] = future
	f.call(f.actor, "PUT", "/studio/onboarding", catalog, 200, &profile)
	if !profile.Configured || !profile.HasUpcomingSessions || len(profile.Services) != 1 {
		t.Fatal("future catalog unavailable", profile)
	}
	var invitation struct {
		Token string `json:"guest_token"`
	}
	f.call(f.actor, "POST", "/studio/guest-sessions", map[string]string{"guest_id": "visitor"}, 200, &invitation)
	if invitation.Token == "" {
		t.Fatal("missing invitation")
	}
	t.Cleanup(func() { f.exec("DELETE FROM booking.access_sessions WHERE studio_id=$1", studio) })
	id := studio + ".class-1"
	f.call(f.actor, "POST", "/studio/sessions/"+id+"/quota", map[string]any{"action": "publish", "seats": 2, "command_id": "p"}, 200, nil)
	f.call(f.actor, "POST", "/studio/sessions/"+id+"/quota", map[string]any{"action": "book", "seats": 1, "guest_name": "Анна", "command_id": "b"}, 200, nil)
	// Model an earlier import whose slots have now all passed, with its history intact.
	f.exec("UPDATE booking.sessions SET starts_at=$1 WHERE id=$2", past, id)
	f.call(f.actor, "GET", "/studio/onboarding", nil, 200, &profile)
	if !profile.Configured || profile.HasUpcomingSessions {
		t.Fatal("incorrect recovery state", profile)
	}
	original, err := f.inv.Schedule(t.Context(), studio)
	if err != nil || len(original) != 1 {
		t.Fatalf("history: %v %v", original, err)
	}

	// A source may keep its local reference when correcting a date.
	session["starts_at"] = future.Add(24 * time.Hour)
	for range 2 {
		f.call(f.actor, "PUT", "/studio/onboarding", catalog, 200, &profile)
	}
	if !profile.HasUpcomingSessions || len(profile.Services) != 1 {
		t.Fatal("recovered schedule unavailable", profile)
	}
	sessions, err := f.inv.Schedule(t.Context(), studio)
	if err != nil || len(sessions) != 2 || !reflect.DeepEqual(original[0], sessions[0]) {
		t.Fatalf("archive changed: %v; %v", sessions, err)
	}
	if sessions[1].ID == id || sessions[1].Published != 0 || sessions[1].Publishable != 2 {
		t.Fatal("invalid new slot", sessions[1])
	}
	hash := sha256.Sum256([]byte(invitation.Token))
	var linked string
	if err := f.inv.DB.QueryRow("SELECT guest_id FROM booking.access_sessions WHERE studio_id=$1 AND token_hash=$2", studio, hash[:]).Scan(&linked); err != nil || linked != "visitor" {
		t.Fatal("guest link lost", err)
	}
	session["capacity"] = 10
	f.call(f.actor, "PUT", "/studio/onboarding", catalog, 409, nil)
}
