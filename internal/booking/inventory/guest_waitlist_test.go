package inventory_test

import (
	"strings"
	"testing"

	"freeslot.local/app/internal/booking/checkout"
	"freeslot.local/app/internal/booking/inventory"
)

func TestWaitlistShowsContactsOnTheMatchingRequest(t *testing.T) {
	f := newFixture(t)
	f.exec("INSERT INTO booking.services(studio_id,id) VALUES($1,'jump')", f.actor.StudioID)
	legacy := f.wait("pair", preferences())
	p := preferences()
	p.ServiceID = "jump"
	cmd := map[string]any{"command_id": "with-contact", "preferences": p, "guest_name": "Мария Ивановна Соколова", "guest_phone": "123"}
	f.call(f.actor, "POST", "/guest/wait-requests", cmd, 400, nil)
	cmd["guest_phone"] = "8 (900) 000-00-00"
	var req inventory.WaitRequest
	f.call(f.actor, "POST", "/guest/wait-requests", cmd, 200, &req)
	f.call(f.actor, "POST", "/guest/wait-requests", cmd, 200, nil)
	p.GroupSize = 1
	f.call(f.actor, "PATCH", "/guest/wait-requests/"+req.RequestID, map[string]any{
		"command_id": "edit", "expected_version": req.Version, "preferences": p,
	}, 200, nil)
	var list struct {
		Requests []struct {
			ID    string `json:"request_id"`
			Name  string `json:"guest_name"`
			Phone string `json:"guest_phone"`
		}
	}
	f.call(f.actor, "GET", "/studio/waitlist", nil, 200, &list)
	if len(list.Requests) != 2 || list.Requests[0].ID != legacy.RequestID ||
		list.Requests[0].Name != "" || list.Requests[0].Phone != "" || list.Requests[1].ID != req.RequestID ||
		list.Requests[1].Name != cmd["guest_name"] || list.Requests[1].Phone != "+79000000000" {
		t.Fatal("waitlist returned incorrect per-request contacts")
	}
	for _, path := range []string{"/guest/wait-requests", "/internal/guest-context"} {
		resp := serve(f.mux, f.actor, "GET", path, nil)
		if resp.Code != 200 || strings.Contains(resp.Body.String(), "guest_phone") || strings.Contains(resp.Body.String(), "guest_name") {
			t.Errorf("unexpected contact fields or response status on %s", path)
		}
	}
}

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

func TestSeparateActivityRequests(t *testing.T) {
	f := newFixture(t)
	f.exec("INSERT INTO booking.services(studio_id,id) VALUES($1,'jump')", f.actor.StudioID)
	f.exec("UPDATE booking.sessions SET service_id='jump',price_per_seat=600000,deposit_per_seat=0 WHERE id=$1", f.sat)
	wheel := f.wait("pair", preferences())
	p := preferences()
	p.ServiceID = "jump"
	p.Windows[0].Weekdays = []int{6}
	p.Windows[0].EarliestLocal = "00:00"
	p.BudgetTotalMinor = 0
	p.BudgetUnlimited = true
	f.call(f.actor, "PATCH", "/guest/wait-requests/"+wheel.RequestID, map[string]any{"command_id": "overwrite", "expected_version": wheel.Version, "preferences": p}, 400, nil)
	var thread inventory.RequestThread
	f.call(f.actor, "POST", "/guest/request-threads", inventory.StartThread{CommandID: "start", ServiceID: "jump"}, 200, &thread)
	var req inventory.WaitRequest
	create := map[string]any{"command_id": "submit", "thread_id": thread.RequestID, "preferences": p}
	f.call(f.actor, "POST", "/guest/wait-requests", create, 200, &req)
	f.call(f.actor, "POST", "/guest/wait-requests", create, 200, &req)
	if req.RequestID != thread.RequestID {
		t.Fatal("draft lost its conversation")
	}
	q := f.only("pair")
	if q.TotalMinor != 1200000 {
		t.Fatal(q)
	}
	var booking checkout.BookingStatus
	f.call(f.actor, "POST", "/guest/offers/"+q.OfferID+"/accept", checkout.AcceptRequest{CommandID: "book", ExpectedVersion: q.Version}, 200, &booking)
	var queue guestQueue
	f.call(f.actor, "GET", "/guest/wait-requests", nil, 200, &queue)
	if booking.Status != "CONFIRMED" || len(queue.Requests) != 1 || queue.Requests[0].RequestID != wheel.RequestID {
		t.Fatalf("independent booking: %v, %v", booking, queue)
	}
	f.call(f.actor, "POST", "/guest/waitlist/leave", map[string]string{"command_id": "leave-one", "request_id": wheel.RequestID}, 200, nil)
	f.call(f.actor, "GET", "/guest/bookings/"+booking.BookingID, nil, 200, &booking)
	if booking.Status != "CONFIRMED" {
		t.Fatal(booking)
	}
}

func TestReplaceOnlyAfterNewRequestIsReady(t *testing.T) {
	f := newFixture(t)
	f.exec("INSERT INTO booking.services(studio_id,id) VALUES($1,'jump')", f.actor.StudioID)
	old := f.wait("pair", preferences())
	f.cancel("1")
	f.cancel("2")
	offer := f.only("pair")
	var draft inventory.RequestThread
	f.call(f.actor, "POST", "/guest/request-threads", inventory.StartThread{CommandID: "new", ServiceID: "jump", Replaces: old.RequestID}, 200, &draft)
	if f.only("pair") != offer {
		t.Fatal("starting a draft consumed the original offer")
	}
	p := preferences()
	p.ServiceID = "jump"
	in := map[string]any{"thread_id": draft.RequestID, "command_id": "finish", "preferences": p}
	f.call(f.actor, "POST", "/guest/wait-requests", in, 200, nil)
	f.call(f.actor, "POST", "/guest/wait-requests", in, 200, nil)
	var queue guestQueue
	f.call(f.actor, "GET", "/guest/wait-requests", nil, 200, &queue)
	if len(queue.Requests) != 1 || queue.Requests[0].RequestID != draft.RequestID || len(f.offers("pair")) != 0 {
		t.Fatal(queue)
	}
}

func TestReplaceUnsubmittedDraft(t *testing.T) {
	f := newFixture(t)
	f.exec("INSERT INTO booking.services(studio_id,id) VALUES($1,'jump')", f.actor.StudioID)
	var wheel, jump inventory.RequestThread
	f.call(f.actor, "POST", "/guest/request-threads", inventory.StartThread{CommandID: "wheel", ServiceID: "wheel"}, 200, &wheel)
	f.call(f.actor, "POST", "/guest/request-threads", inventory.StartThread{CommandID: "jump", ServiceID: "jump", Replaces: wheel.RequestID}, 200, &jump)
	p := preferences()
	p.ServiceID = "jump"
	f.call(f.actor, "POST", "/guest/wait-requests", map[string]any{"thread_id": jump.RequestID, "command_id": "submit", "preferences": p}, 200, nil)
	var list struct{ Threads []inventory.RequestThread }
	f.call(f.actor, "GET", "/guest/wait-requests", nil, 200, &list)
	states := map[string]string{}
	for _, r := range list.Threads {
		states[r.RequestID] = r.Status
	}
	if states[wheel.RequestID] != "closed" || states[jump.RequestID] != "waiting" {
		t.Fatal(states)
	}
}

func TestStartWithoutActivityAndBindSameConversation(t *testing.T) {
	f := newFixture(t)
	var draft, replay inventory.RequestThread
	start := inventory.StartThread{CommandID: "start"}
	f.call(f.actor, "POST", "/guest/request-threads", start, 200, &draft)
	f.call(f.actor, "POST", "/guest/request-threads", start, 200, &replay)
	if draft != replay || draft.ServiceID != "" || draft.RequestID == "" {
		t.Fatal(draft, replay)
	}
	bind := inventory.StartThread{CommandID: "bind", DraftID: draft.RequestID, ServiceID: "wheel"}
	other := f.actor
	other.GuestID = "another"
	f.call(other, "POST", "/internal/request-threads", bind, 409, nil)
	var bound inventory.RequestThread
	f.call(f.actor, "POST", "/internal/request-threads", bind, 200, &bound)
	if bound.RequestID != draft.RequestID || bound.ServiceID != "wheel" {
		t.Fatal(bound)
	}
	var req inventory.WaitRequest
	f.call(f.actor, "POST", "/guest/wait-requests", map[string]any{"thread_id": draft.RequestID, "command_id": "save", "preferences": preferences()}, 200, &req)
	if req.RequestID != draft.RequestID {
		t.Fatal(req)
	}
	f.call(f.actor, "POST", "/guest/request-threads", inventory.StartThread{CommandID: "next"}, 200, &draft)
	bind.CommandID, bind.DraftID = "bind-next", draft.RequestID
	f.call(f.actor, "POST", "/internal/request-threads", bind, 200, &bound)
	if bound.RequestID != req.RequestID || bound.Status != "waiting" {
		t.Fatal("duplicate activity did not reference the existing request", bound)
	}
}
