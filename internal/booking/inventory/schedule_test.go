package inventory_test

import (
	"reflect"
	"testing"
	"time"
)

func TestPostgresAppendWeeklySchedule(t *testing.T) {
	f := newFixture(t)
	studio := f.actor.StudioID
	f.exec("UPDATE booking.inventory_studios SET timezone='Europe/Berlin' WHERE id=$1", studio)
	before, err := f.inv.Schedule(t.Context(), studio)
	if err != nil {
		t.Fatal(err)
	}

	zone, err := time.LoadLocation("Europe/Berlin")
	if err != nil {
		t.Fatal(err)
	}
	// The last Sunday of March skips 02:00. Start one week before the change.
	marchEnd := time.Date(time.Now().Year()+1, time.March, 31, 17, 0, 0, 0, zone)
	first := marchEnd.AddDate(0, 0, -int(marchEnd.Weekday())-7)
	const layout = "2006-01-02T15:04"
	lesson := map[string]any{"ref": "series", "service_id": "wheel", "starts_local": first.Format(layout), "weekly_count": 3,
		"capacity": 4, "price_per_seat_minor": 50000, "deposit_per_seat_minor": 0,
		"bookings": []map[string]any{{"ref": "existing", "seats": 2}}}
	catalog := map[string]any{"services": []map[string]string{{"service_id": "wheel", "name": "wheel"}}, "sessions": []any{lesson}}
	body := map[string]any{"catalog": catalog, "command_id": "add-weekly"}
	f.call(f.actor, "POST", "/studio/schedule", body, 200, nil)
	f.call(f.actor, "POST", "/studio/schedule", body, 200, nil)
	sessions, err := f.inv.Schedule(t.Context(), studio)
	if err != nil || len(sessions) != len(before)+3 || !reflect.DeepEqual(before, sessions[:len(before)]) {
		t.Fatalf("append changed existing schedule or duplicated dates: %v %v", sessions, err)
	}
	for n, s := range sessions[len(before):] {
		want := first.AddDate(0, 0, n*7)
		remaining := 4
		if n == 0 {
			remaining = 2
		}
		if !s.StartsAt.Equal(want) || s.Free != 0 || s.Publishable != remaining {
			t.Fatalf("week %d: %+v, want %s and %d seats to publish", n, s, want, remaining)
		}
	}
	// A repeated reference under a different command cannot overwrite seats or prices.
	body["command_id"] = "another-key"
	f.call(f.actor, "POST", "/studio/schedule", body, 409, nil)

	lesson["ref"] = "gap"
	lesson["starts_local"] = first.Format("2006-01-02") + "T02:30"
	f.call(f.actor, "POST", "/studio/schedule", body, 400, nil)
	lesson["starts_local"] = time.Now().AddDate(0, 0, -1).Format(layout)
	f.call(f.actor, "POST", "/studio/schedule", body, 400, nil)
	after, err := f.inv.Schedule(t.Context(), studio)
	if err != nil || !reflect.DeepEqual(sessions, after) {
		t.Fatalf("invalid series changed schedule: %v", err)
	}
}
