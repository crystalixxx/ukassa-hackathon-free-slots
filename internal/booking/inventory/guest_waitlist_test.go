package inventory_test

import (
	"testing"

	"freeslot.local/app/internal/booking/checkout"
	"freeslot.local/app/internal/booking/inventory"
)

type guestQueue struct {
	Requests    []inventory.WaitRequest
	OfferStates []struct {
		OfferID   string `json:"offer_id"`
		Status    string
		BookingID string `json:"booking_id"`
	} `json:"offer_states"`
}

func TestPostgresGuestLeavesQueueWithoutLosingBooking(t *testing.T) {
	f := newFixture(t)
	f.cancel("1")
	f.cancel("2")
	p := preferences()
	p.GroupSize = 1
	create := func(key string) inventory.WaitRequest {
		var req inventory.WaitRequest
		f.call(f.actor, "POST", "/guest/wait-requests", map[string]any{"command_id": key, "preferences": p}, 200, &req)
		return req
	}
	create("with-booking")
	held := f.only("pair")
	var b checkout.BookingStatus
	f.call(f.actor, "POST", "/guest/offers/"+held.OfferID+"/accept", checkout.AcceptRequest{CommandID: "accept", ExpectedVersion: held.Version}, 200, &b)
	waiting := create("still-waiting")
	open := f.only("pair")
	f.wait("next", p)
	leave := map[string]any{"command_id": "exit"}
	f.call(f.actor, "POST", "/guest/waitlist/leave", leave, 200, nil)
	f.free(1)
	if f.only("next").SessionID != f.fri {
		t.Fatal("did not hand over released offer")
	}
	var queue guestQueue
	f.call(f.actor, "GET", "/guest/wait-requests", nil, 200, &queue)
	states := map[string]string{}
	for _, s := range queue.OfferStates {
		states[s.OfferID] = s.Status
		if s.OfferID == held.OfferID && s.BookingID != b.BookingID {
			t.Fatal(s)
		}
	}
	if len(queue.Requests) != 0 || states[open.OfferID] != "left" || states[held.OfferID] != "held" {
		t.Fatalf("after exit: %+v", queue)
	}
	f.call(f.actor, "PATCH", "/guest/wait-requests/"+waiting.RequestID, map[string]any{"command_id": "late", "preferences": p, "expected_version": waiting.Version}, 404, nil)
	f.call(f.actor, "POST", "/guest/offers/"+open.OfferID+"/accept", checkout.AcceptRequest{CommandID: "late-accept", ExpectedVersion: open.Version}, 409, nil)
	f.transition(b.BookingID, false)
	if len(f.offers("pair")) != 0 {
		t.Fatal("re-enrolled after reserve expired")
	}
	newReq := create("return")
	f.call(f.actor, "POST", "/guest/waitlist/leave", leave, 200, nil)
	f.call(f.actor, "GET", "/guest/wait-requests", nil, 200, &queue)
	if len(queue.Requests) != 1 || queue.Requests[0].RequestID != newReq.RequestID {
		t.Fatal("replayed leave canceled new request")
	}
}

func TestPostgresGuestOfferHistory(t *testing.T) {
	for _, status := range []string{"declined", "expired", "stale"} {
		t.Run(status, func(t *testing.T) {
			f := newFixture(t)
			p := preferences()
			p.GroupSize = 1
			f.cancel("1")
			input := map[string]any{"command_id": "create", "preferences": p}
			var req, replay inventory.WaitRequest
			f.call(f.actor, "POST", "/guest/wait-requests", input, 200, &req)
			f.call(f.actor, "POST", "/guest/wait-requests", input, 200, &replay)
			if req.RequestID != replay.RequestID {
				t.Fatal("different request on retry")
			}
			input["command_id"] = "fresh-tab"
			f.call(f.actor, "POST", "/guest/wait-requests", input, 409, nil)
			q := f.only("pair")
			switch status {
			case "declined":
				f.call(f.actor, "POST", "/guest/offers/"+q.OfferID+"/decline", map[string]any{"command_id": "decline", "expected_version": q.Version}, 200, nil)
			case "expired":
				f.exec("UPDATE booking.offers SET valid_until=NOW() WHERE id=$1", q.OfferID)
			case "stale":
				f.call(f.actor, "POST", "/studio/sessions/"+f.fri+"/quota", map[string]any{"action": "withdraw", "seats": 1, "command_id": "take"}, 200, nil)
			}
			var queue guestQueue
			f.call(f.actor, "GET", "/guest/wait-requests", nil, 200, &queue)
			if len(queue.OfferStates) != 1 || queue.OfferStates[0].Status != status {
				t.Fatalf("missing %s: %+v", status, queue)
			}
		})
	}
}
