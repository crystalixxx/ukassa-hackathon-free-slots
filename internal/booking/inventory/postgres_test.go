package inventory_test

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"freeslot.local/app/internal/booking/checkout"
	"freeslot.local/app/internal/booking/inventory"
	"freeslot.local/app/internal/platform"
)

type fixture struct {
	t        *testing.T
	inv      inventory.Inventory
	mux      *http.ServeMux
	actor    platform.Actor
	fri, sat string
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	dsn := os.Getenv("BOOKING_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("set BOOKING_TEST_DATABASE_URL to a disposable migrated PostgreSQL database")
	}
	db, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	studio := "inventory-test-" + rand.Text()
	f := &fixture{t: t, inv: inventory.Inventory{DB: db}, mux: http.NewServeMux(), actor: platform.Actor{StudioID: studio, GuestID: "pair"}, fri: studio + "-fri", sat: studio + "-sat"}
	prior := platform.DemoActor
	platform.DemoActor = f.actor
	t.Cleanup(func() { platform.DemoActor = prior })
	orders := checkout.New(db, &f.inv)
	t.Setenv("YOOKASSA_MCP_TOKEN", "test-token")
	t.Setenv("YOOKASSA_STUDIO_ID", studio)
	if err := orders.EnablePayments(); err != nil {
		t.Fatal(err)
	}
	f.inv.AcceptsDeposits = orders.AcceptsDeposits
	f.inv.Register(f.mux)
	orders.Register(f.mux)
	t.Cleanup(func() {
		for _, query := range []string{
			"DELETE FROM booking.outbox WHERE event->>'studio_id'=$1",
			"DELETE FROM booking.checkout_invoices WHERE booking_id IN (SELECT id FROM booking.checkout_orders WHERE studio_id=$1)",
			"DELETE FROM booking.checkout_consents WHERE booking_id IN (SELECT id FROM booking.checkout_orders WHERE studio_id=$1)",
			"DELETE FROM booking.checkout_orders WHERE studio_id=$1",
			"DELETE FROM booking.accept_commands WHERE studio_id=$1",
			"DELETE FROM booking.orders WHERE studio_id=$1",
			"DELETE FROM booking.inventory_commands WHERE studio_id=$1",
			"DELETE FROM booking.cancel_commands WHERE studio_id=$1",
			"DELETE FROM booking.original_bookings WHERE session_id IN (SELECT id FROM booking.sessions WHERE studio_id=$1)",
			"DELETE FROM booking.offers WHERE request_id IN (SELECT id FROM booking.wait_requests WHERE studio_id=$1)",
			"DELETE FROM booking.request_drafts WHERE studio_id=$1",
			"DELETE FROM booking.wait_requests WHERE studio_id=$1",
			"DELETE FROM booking.sessions WHERE studio_id=$1",
			"DELETE FROM booking.services WHERE studio_id=$1",
			"DELETE FROM booking.access_sessions WHERE studio_id=$1",
			"DELETE FROM booking.inventory_studios WHERE id=$1",
		} {
			if _, err := db.Exec(query, studio); err != nil {
				t.Error(err)
			}
		}
	})
	f.exec("INSERT INTO booking.inventory_studios VALUES ($1,'Europe/Moscow')", studio)
	f.exec("INSERT INTO booking.services VALUES ($1,'wheel')", studio)
	f.exec(`INSERT INTO booking.sessions(id,studio_id,starts_at,capacity,service_id,price_per_seat,deposit_per_seat)
 VALUES ($1,$3,date_trunc('week',now(),'UTC')+interval '11 days 16 hours 30 minutes',2,'wheel',250000,50000),
 ($2,$3,date_trunc('week',now(),'UTC')+interval '12 days 14 hours',2,'wheel',270000,50000)`, f.fri, f.sat, studio)
	f.exec("UPDATE booking.sessions SET published_seats=2 WHERE id=$1", f.sat)
	f.exec("INSERT INTO booking.original_bookings(id,session_id,seats) VALUES ($1,$3,1),($2,$3,1)", f.fri+"1", f.fri+"2", f.fri)
	return f
}

func (f *fixture) exec(query string, args ...any) {
	f.t.Helper()
	if _, err := f.inv.DB.Exec(query, args...); err != nil {
		f.t.Fatal(err)
	}
}

func serve(mux *http.ServeMux, a platform.Actor, method, path string, body []byte) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, path, bytes.NewReader(body))
	token := platform.GuestToken
	if strings.HasPrefix(path, "/studio/") {
		token = platform.StudioToken
	}
	if strings.HasPrefix(path, "/internal/") {
		token = platform.ServiceToken()
	}
	r.Header.Set("Authorization", "Bearer "+token)
	r.Header.Set("X-Studio-ID", a.StudioID)
	r.Header.Set("X-Guest-ID", a.GuestID)
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, r)
	return w
}

func (f *fixture) call(a platform.Actor, method, path string, body any, code int, out any) {
	f.t.Helper()
	raw, err := json.Marshal(body)
	if err != nil {
		f.t.Fatal(err)
	}
	w := serve(f.mux, a, method, path, raw)
	if w.Code != code {
		f.t.Fatalf("%s %s: got %d %s, want %d", method, path, w.Code, w.Body, code)
	}
	if out != nil {
		if err := json.Unmarshal(w.Body.Bytes(), out); err != nil {
			f.t.Fatal(err)
		}
	}
}

func preferences() inventory.Preferences {
	return inventory.Preferences{ServiceID: "wheel", GroupSize: 2, BudgetTotalMinor: 600000, Windows: []inventory.Window{{Weekdays: []int{5}, EarliestLocal: "19:00"}}}
}
func (f *fixture) wait(guest string, p inventory.Preferences) inventory.WaitRequest {
	f.t.Helper()
	a := platform.Actor{StudioID: f.actor.StudioID, GuestID: guest}
	var req inventory.WaitRequest
	f.call(a, "POST", "/internal/wait-requests", map[string]any{"command_id": "join", "preferences": p}, 200, &req)
	return req
}
func (f *fixture) offers(guest string) []inventory.Quote {
	f.t.Helper()
	var out struct{ Offers []inventory.Quote }
	f.call(platform.Actor{StudioID: f.actor.StudioID, GuestID: guest}, "GET", "/internal/guest-context", nil, 200, &out)
	return out.Offers
}
func (f *fixture) only(guest string) inventory.Quote {
	f.t.Helper()
	list := f.offers(guest)
	if len(list) != 1 {
		f.t.Fatalf("%s: want one offer, got %+v", guest, list)
	}
	return list[0]
}
func (f *fixture) cancel(suffix string) {
	f.t.Helper()
	if err := f.inv.Cancel(f.t.Context(), f.actor.StudioID, f.fri+suffix, suffix); err != nil {
		f.t.Fatal(err)
	}
	f.call(f.actor, "POST", "/studio/sessions/"+f.fri+"/quota", map[string]any{
		"action": "publish", "seats": 1, "command_id": "publish-" + suffix,
	}, 200, nil)
}
func (f *fixture) eventCount(kind string) int {
	f.t.Helper()
	var count int
	if err := f.inv.DB.QueryRow("SELECT count(*) FROM booking.outbox WHERE event->>'studio_id'=$1 AND event->>'type'=$2", f.actor.StudioID, kind).Scan(&count); err != nil {
		f.t.Fatal(err)
	}
	return count
}
func (f *fixture) free(want int) {
	f.t.Helper()
	s, err := f.inv.Schedule(f.t.Context(), f.actor.StudioID)
	if err != nil || len(s) == 0 || s[0].ID != f.fri || s[0].Free != want {
		f.t.Fatalf("schedule %+v, error %v, want %d free on Friday", s, err, want)
	}
}

func TestPostgresMatchingAndTurns(t *testing.T) {
	f := newFixture(t)
	cheap := preferences()
	cheap.BudgetTotalMinor = 499999
	f.wait("under-budget", cheap)
	first := f.wait("pair", preferences())
	if retry := f.wait("pair", preferences()); retry.RequestID != first.RequestID {
		t.Fatal("retry created another request")
	}
	f.call(f.actor, "POST", "/internal/wait-requests", map[string]any{"command_id": "join", "preferences": cheap}, 409, nil)
	f.wait("next", preferences())
	f.wait("last", preferences())
	f.cancel("1")
	f.cancel("1")
	f.free(1)
	if f.eventCount("OfferReady") != 0 {
		t.Fatal("offered two seats after one cancellation")
	}
	f.cancel("2")
	f.cancel("2")
	q := f.only("pair")
	if q.SessionID != f.fri || q.Seats != 2 || q.TotalMinor != 500000 || q.DepositMinor != 100000 || f.eventCount("OfferReady") != 1 {
		t.Fatalf("wrong first offer %+v", q)
	}
	command := map[string]any{"command_id": "drop", "expected_version": q.Version}
	// Guest routes ignore delegated identity headers and use the session actor.
	f.call(platform.Actor{StudioID: "other", GuestID: "other"}, "POST", "/guest/offers/"+q.OfferID+"/decline", command, 200, nil)
	f.call(f.actor, "POST", "/guest/offers/"+q.OfferID+"/decline", command, 200, nil)
	next := f.only("next")
	if next.OfferID == q.OfferID || f.eventCount("OfferReady") != 2 {
		t.Fatal("decline was not handed on once")
	}
	f.exec("UPDATE booking.offers SET valid_until=now()-interval '1 second' WHERE id=$1", next.OfferID)
	if err := f.inv.RefreshDue(t.Context()); err != nil {
		t.Fatal(err)
	}
	f.only("last")
	// The first guest can still change their ongoing request and get another date.
	p := preferences()
	p.Windows = []inventory.Window{{Weekdays: []int{6}, EarliestLocal: "16:00"}}
	update := map[string]any{"command_id": "change", "expected_version": first.Version, "preferences": p}
	path := "/internal/wait-requests/" + first.RequestID
	f.call(f.actor, "PATCH", path, update, 200, nil)
	if f.only("pair").SessionID != f.sat {
		t.Fatal("updated request did not match Saturday")
	}
	update["command_id"] = "new-key"
	f.call(f.actor, "PATCH", path, update, 409, nil)
}

func TestPostgresZeroDepositConfirmedOnAccept(t *testing.T) {
	f := newFixture(t)
	f.exec("UPDATE booking.sessions SET deposit_per_seat=0 WHERE id=$1", f.fri)
	f.wait("pair", preferences())
	f.cancel("1")
	f.cancel("2")
	q := f.only("pair")
	path := "/guest/offers/" + q.OfferID + "/accept"
	var first checkout.BookingStatus
	for _, key := range []string{"accept", "accept", "retry"} {
		var b checkout.BookingStatus
		f.call(f.actor, "POST", path, checkout.AcceptRequest{CommandID: key, ExpectedVersion: q.Version}, 200, &b)
		if b.Status != "CONFIRMED" || b.Invoice != nil || (first.BookingID != "" && b != first) {
			t.Fatalf("unexpected booking: %+v", b)
		}
		first = b
	}
	f.free(0)
	sessions, err := f.inv.Schedule(t.Context(), f.actor.StudioID)
	want := inventory.Reservation{BookingID: first.BookingID, GuestID: f.actor.GuestID, Seats: 2, Status: "confirmed", TotalMinor: q.TotalMinor, DepositMinor: q.DepositMinor}
	if err != nil || len(sessions) == 0 || len(sessions[0].Reservations) != 1 || sessions[0].Reservations[0] != want {
		t.Fatalf("confirmed seats missing from studio schedule: %+v, %v", sessions, err)
	}
	report, err := checkout.New(f.inv.DB, f.inv).Results(t.Context(), f.actor.StudioID)
	if err != nil || report.Bookings != 1 || report.Seats != 2 || report.Deposits != 0 || report.Value != q.TotalMinor ||
		f.eventCount("BookingConfirmed") != 1 || f.eventCount("CheckoutAuthorized") != 0 {
		t.Fatalf("incorrect zero-deposit result: %+v, %v", report, err)
	}
}

func TestStudioShowsAcceptedGroupPriceAndDeposit(t *testing.T) {
	f := newFixture(t)
	f.exec("UPDATE booking.sessions SET price_per_seat=250010, deposit_per_seat=50005, capacity=3, published_seats=3 WHERE id=$1", f.sat)
	p := preferences()
	p.GroupSize, p.BudgetTotalMinor = 3, 800000
	p.Windows = []inventory.Window{{Weekdays: []int{6}, EarliestLocal: "00:00"}}
	f.wait(f.actor.GuestID, p)
	q := f.only(f.actor.GuestID)
	if q.Seats != 3 || q.TotalMinor != 750030 || q.DepositMinor != 150015 {
		t.Fatal(q)
	}
	var b checkout.BookingStatus
	f.call(f.actor, "POST", "/guest/offers/"+q.OfferID+"/accept", checkout.AcceptRequest{CommandID: "book", ExpectedVersion: q.Version}, 200, &b)
	f.exec("UPDATE booking.sessions SET price_per_seat=300000, deposit_per_seat=70000 WHERE id=$1", f.sat)
	schedule, err := f.inv.Schedule(t.Context(), f.actor.StudioID)
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range schedule {
		if s.ID == f.sat && len(s.Reservations) == 1 {
			r := s.Reservations[0]
			if r.BookingID == b.BookingID && r.TotalMinor == q.TotalMinor && r.DepositMinor == q.DepositMinor {
				return
			}
		}
	}
	t.Fatalf("schedule lost the accepted group amounts: %+v", schedule)
}

func TestPostgresPatchReconcilesOpenOffer(t *testing.T) {
	tests := []struct {
		name        string
		change      func(*inventory.Preferences)
		wantSession string
		wantSeats   int
	}{
		{"larger group", func(p *inventory.Preferences) { p.GroupSize = 3 }, "fri", 3},
		{"lower budget", func(p *inventory.Preferences) { p.BudgetTotalMinor = 499999 }, "", 0},
		{"different weekday", func(p *inventory.Preferences) { p.Windows[0].Weekdays = []int{6}; p.Windows[0].EarliestLocal = "16:00" }, "sat", 2},
		{"later start", func(p *inventory.Preferences) { p.Windows[0].EarliestLocal = "19:31" }, "", 0},
		{"still fits at local start", func(p *inventory.Preferences) { p.Windows[0].EarliestLocal = "19:30" }, "fri", 2},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture(t)
			f.exec("INSERT INTO booking.services(studio_id,id) VALUES ($1,'painting')", f.actor.StudioID)
			f.exec("UPDATE booking.sessions SET capacity=3,published_seats=1 WHERE id=$1", f.fri)
			f.cancel("1")
			f.cancel("2")
			p := preferences()
			p.BudgetTotalMinor = 750000
			req := f.wait("pair", p)
			old := f.only("pair")
			f.wait("next", preferences())
			tc.change(&p)
			update := map[string]any{"command_id": "change", "expected_version": req.Version, "preferences": p}
			for range 2 {
				f.call(f.actor, "PATCH", "/internal/wait-requests/"+req.RequestID, update, 200, nil)
			}
			if tc.wantSeats == 0 {
				if got := f.offers("pair"); len(got) != 0 {
					t.Fatalf("unexpected offers: %+v", got)
				}
			} else {
				got := f.only("pair")
				if got.SessionID != f.actor.StudioID+"-"+tc.wantSession || got.Seats != tc.wantSeats {
					t.Fatalf("offer after PATCH: %+v", got)
				}
				if got.SessionID == old.SessionID && got.Seats == old.Seats {
					if got != old || f.eventCount("OfferReady") != 1 {
						t.Fatal("compatible PATCH changed the quote or deadline")
					}
					return
				}
			}
			var failure struct{ Code string }
			f.call(f.actor, "POST", "/guest/offers/"+old.OfferID+"/accept",
				map[string]any{"command_id": "accept-old", "expected_version": old.Version}, 409, &failure)
			if failure.Code != "stale_version" {
				t.Fatalf("old quote returned %s", failure.Code)
			}
			if tc.wantSession != "fri" && f.only("next").SessionID != f.fri {
				t.Fatal("Friday was not offered to the next guest")
			}
		})
	}
}

func TestPostgresAlternativeAndIsolation(t *testing.T) {
	f := newFixture(t)
	f.wait("pair", preferences())
	f.cancel("1")
	f.cancel("2")
	q := f.only("pair")
	query := map[string]any{"offer_id": q.OfferID, "window": inventory.Window{Weekdays: []int{6}, EarliestLocal: "16:00"}, "group_size": 2}
	const search = "/internal/tools/search_alternatives"
	var result struct{ Options []inventory.Option }
	f.call(platform.Actor{StudioID: "other", GuestID: "pair"}, "POST", search, query, 404, nil)
	f.call(platform.Actor{StudioID: f.actor.StudioID, GuestID: "other"}, "POST", search, query, 404, nil)
	f.call(platform.Actor{}, "POST", search, query, 403, nil)
	f.call(f.actor, "POST", search, query, 200, &result)
	if len(result.Options) != 1 || result.Options[0].TotalMinor != 540000 {
		t.Fatalf("wrong option %+v", result)
	}
	choice := map[string]any{"command_id": "switch", "offer_id": q.OfferID, "expected_version": 1, "chosen_option": result.Options[0]}
	f.exec("UPDATE booking.sessions SET price_per_seat=290000 WHERE id=$1", f.sat)
	f.call(f.actor, "POST", search, query, 200, &result)
	if len(result.Options) != 1 || result.Options[0].TotalMinor != 580000 {
		t.Fatalf("missing over-budget option %+v", result)
	}
	f.call(f.actor, "POST", "/internal/tools/switch_offer", choice, 409, nil)
	if got := f.only("pair"); got != q {
		t.Fatalf("lost original offer: %+v", got)
	}
	f.exec("UPDATE booking.sessions SET price_per_seat=270000,capacity=1,published_seats=1 WHERE id=$1", f.sat)
	f.call(f.actor, "POST", "/internal/tools/switch_offer", choice, 409, nil)
	if got := f.only("pair"); got != q {
		t.Fatalf("lost Friday after losing seats: %+v", got)
	}
	f.exec("UPDATE booking.sessions SET capacity=2,published_seats=2 WHERE id=$1", f.sat)
	f.wait("next", preferences())
	var switched, retry inventory.Quote
	f.call(f.actor, "POST", "/internal/tools/switch_offer", choice, 200, &switched)
	f.call(f.actor, "POST", "/internal/tools/switch_offer", choice, 200, &retry)
	if switched != retry || switched.SessionID != f.sat || switched.TotalMinor != 540000 || switched != f.only("pair") || f.only("next").SessionID != f.fri {
		t.Fatal("switch/retry did not allocate each session exactly once")
	}
}

type failAtCommit struct{ inventory.Inventory }

func (f failAtCommit) HoldOffer(ctx context.Context, tx *sql.Tx, a platform.Actor, id string, v int, booking string) (inventory.Quote, error) {
	q, err := f.Inventory.HoldOffer(ctx, tx, a, id, v, booking)
	if err != nil {
		return q, err
	}
	// Simulate failure only at commit, after Checkout has also written the order and event.
	_, err = tx.ExecContext(ctx, `CREATE TEMP TABLE inventory_rollback_probe (session_id text REFERENCES booking.sessions
 DEFERRABLE INITIALLY DEFERRED) ON COMMIT DROP; INSERT INTO inventory_rollback_probe VALUES ('missing-rollback-test-session')`)
	return q, err
}

func TestPostgresAcceptRollbackAndSeats(t *testing.T) {
	f := newFixture(t)
	f.wait("pair", preferences())
	f.cancel("1")
	f.cancel("2")
	q := f.only("pair")
	path := "/guest/offers/" + q.OfferID + "/accept"
	failed := http.NewServeMux()
	ordersModule := checkout.New(f.inv.DB, failAtCommit{f.inv})
	if err := ordersModule.EnablePayments(); err != nil {
		t.Fatal(err)
	}
	ordersModule.Register(failed)
	if w := serve(failed, f.actor, "POST", path, []byte(`{"command_id":"failed","expected_version":1}`)); w.Code != 500 {
		t.Fatalf("expected commit failure: %d %s", w.Code, w.Body)
	}
	var orders int
	if err := f.inv.DB.QueryRow("SELECT count(*) FROM booking.orders WHERE studio_id=$1", f.actor.StudioID).Scan(&orders); err != nil {
		t.Fatal(err)
	}
	if orders != 0 || f.eventCount("CheckoutAuthorized") != 0 || f.only("pair") != q {
		t.Fatal("partial acceptance survived rollback")
	}
	f.free(2)
	done := make(chan *httptest.ResponseRecorder, 2)
	for _, body := range []string{`{"command_id":"a","expected_version":1}`, `{"command_id":"b","expected_version":1}`} {
		go func() { done <- serve(f.mux, f.actor, "POST", path, []byte(body)) }()
	}
	var id string
	for range 2 {
		w := <-done
		var b checkout.BookingStatus
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &b) != nil || b.BookingID == "" || (id != "" && b.BookingID != id) {
			t.Fatalf("accept race: %d %s", w.Code, w.Body)
		}
		id = b.BookingID
	}
	f.free(0)
	if f.eventCount("CheckoutAuthorized") != 1 {
		t.Fatal("duplicate accept")
	}
	f.exec("UPDATE booking.offers SET valid_until=now()-interval '1 hour' WHERE id=$1", q.OfferID)
	if err := f.inv.RefreshDue(t.Context()); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		f.transition(id, true)
	}
	f.free(0)
}

func (f *fixture) transition(id string, confirm bool) {
	f.t.Helper()
	tx, err := f.inv.DB.Begin()
	if err != nil {
		f.t.Fatal(err)
	}
	defer tx.Rollback()
	if confirm {
		err = f.inv.ConfirmHold(f.t.Context(), tx, id)
	} else {
		err = f.inv.ReleaseHold(f.t.Context(), tx, id)
	}
	if err != nil {
		f.t.Fatal(err)
	}
	if err := tx.Commit(); err != nil {
		f.t.Fatal(err)
	}
}

func TestPostgresConcurrentHoldsAndRelease(t *testing.T) {
	f := newFixture(t)
	f.wait("pair", preferences())
	f.wait("next", preferences())
	f.cancel("1")
	f.cancel("2")
	q := f.only("pair")
	type outcome struct {
		id  string
		err error
	}
	results := make(chan outcome, 2)
	for range 2 {
		go func() {
			id := rand.Text()
			tx, err := f.inv.DB.Begin()
			if err == nil {
				defer tx.Rollback()
				_, err = f.inv.HoldOffer(t.Context(), tx, f.actor, q.OfferID, q.Version, id)
				if err == nil {
					err = tx.Commit()
				}
			}
			results <- outcome{id, err}
		}()
	}
	var winner string
	for range 2 {
		r := <-results
		if r.err == nil && winner == "" {
			winner = r.id
		} else if !errors.Is(r.err, inventory.ErrPlacesUnavailable) {
			t.Fatalf("competing hold: %v", r.err)
		}
	}
	if winner == "" {
		t.Fatal("neither hold succeeded")
	}
	f.free(0)
	for range 2 {
		f.transition(winner, false)
	}
	f.free(2)
	f.only("next")
	if f.eventCount("OfferReady") != 2 {
		t.Fatal("duplicate rematch")
	}
}

func TestPostgresSplitSeatsAndRequote(t *testing.T) {
	f := newFixture(t)
	// One free seat in each of two eligible sessions cannot satisfy a pair.
	f.exec("UPDATE booking.sessions SET capacity=1,published_seats=1 WHERE id=$1", f.sat)
	p := preferences()
	p.Windows = append(p.Windows, inventory.Window{Weekdays: []int{6}, EarliestLocal: "16:00"})
	f.wait("pair", p)
	f.cancel("1")
	if f.eventCount("OfferReady") != 0 {
		t.Fatal("matched seats across sessions")
	}
	f.cancel("2")
	q := f.only("pair")
	f.exec("UPDATE booking.sessions SET price_per_seat=260000 WHERE id=$1", f.fri)
	var failure struct{ Code string }
	f.call(f.actor, "POST", "/guest/offers/"+q.OfferID+"/accept", map[string]any{"command_id": "old", "expected_version": q.Version}, 409, &failure)
	if failure.Code != "stale_version" {
		t.Fatalf("changed price: %s", failure.Code)
	}
	if err := f.inv.RefreshDue(t.Context()); err != nil {
		t.Fatal(err)
	}
	newQuote := f.only("pair")
	if newQuote.OfferID == q.OfferID || newQuote.TotalMinor != 520000 {
		t.Fatalf("missing new consent terms %+v", newQuote)
	}
	f.exec("UPDATE booking.offers SET valid_until=now() WHERE id=$1", newQuote.OfferID)
	f.call(f.actor, "POST", "/guest/offers/"+newQuote.OfferID+"/accept", map[string]any{"command_id": "expired", "expected_version": newQuote.Version}, 409, &failure)
	if failure.Code != "offer_expired" {
		t.Fatalf("expired offer: %s", failure.Code)
	}
	f.free(2)
}

func TestPostgresConcurrentSwitchToLastSeats(t *testing.T) {
	f := newFixture(t)
	f.exec("UPDATE booking.sessions SET capacity=4,published_seats=2 WHERE id=$1", f.fri)
	f.wait("pair", preferences())
	f.wait("second", preferences())
	f.cancel("1")
	f.cancel("2")
	type attempt struct {
		actor platform.Actor
		offer inventory.Quote
		body  []byte
	}
	var attempts []attempt
	for _, guest := range []string{"pair", "second"} {
		a := platform.Actor{StudioID: f.actor.StudioID, GuestID: guest}
		q := f.only(guest)
		var search struct{ Options []inventory.Option }
		f.call(a, "POST", "/internal/tools/search_alternatives", map[string]any{"offer_id": q.OfferID, "window": inventory.Window{Weekdays: []int{6}, EarliestLocal: "16:00"}, "group_size": 2}, 200, &search)
		if len(search.Options) != 1 {
			t.Fatalf("missing Saturday for %s", guest)
		}
		body := map[string]any{"command_id": "switch", "expected_version": 1, "offer_id": q.OfferID, "chosen_option": search.Options[0]}
		raw, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		attempts = append(attempts, attempt{a, q, raw})
	}
	type result struct {
		attempt
		response *httptest.ResponseRecorder
	}
	done := make(chan result, 2)
	start := make(chan struct{})
	for _, a := range attempts {
		go func() {
			<-start
			done <- result{a, serve(f.mux, a.actor, "POST", "/internal/tools/switch_offer", a.body)}
		}()
	}
	close(start)
	winners := 0
	var winner, loser platform.Actor
	var winningOffer inventory.Quote
	for range 2 {
		r := <-done
		current := f.only(r.actor.GuestID)
		switch r.response.Code {
		case 200:
			winners++
			winner, winningOffer = r.actor, current
			if current.SessionID != f.sat {
				t.Fatal("winner missing Saturday")
			}
		case 409:
			loser = r.actor
			if current != r.offer || !strings.Contains(r.response.Body.String(), "places_unavailable") {
				t.Fatalf("loser lost Friday: %s", r.response.Body)
			}
		default:
			t.Fatal(r.response.Body)
		}
	}
	if winners != 1 {
		t.Fatalf("switch winners: %d", winners)
	}

	// Both authenticated guests attempt to accept the only Saturday offer.
	path := "/guest/offers/" + winningOffer.OfferID + "/accept"
	start = make(chan struct{})
	accepted := make(chan *httptest.ResponseRecorder, 1)
	rejected := make(chan *httptest.ResponseRecorder, 1)
	session := func(actor platform.Actor) string {
		key := make([]byte, 32)
		rand.Read(key)
		token := hex.EncodeToString(key)
		digest := sha256.Sum256([]byte(token))
		f.exec("INSERT INTO booking.access_sessions(token_hash,studio_id,role,guest_id) VALUES($1,$2,'guest',$3)",
			digest[:], actor.StudioID, actor.GuestID)
		return token
	}
	tryAccept := func(token string, result chan<- *httptest.ResponseRecorder) {
		<-start
		r := httptest.NewRequest("POST", path, strings.NewReader(fmt.Sprintf(
			`{"command_id":"accept-saturday","expected_version":%d}`, winningOffer.Version)))
		r.Header.Set("Authorization", "Bearer "+token)
		w := httptest.NewRecorder()
		f.mux.ServeHTTP(w, r)
		result <- w
	}
	go tryAccept(session(winner), accepted)
	go tryAccept(session(loser), rejected)
	close(start)
	a, b := <-accepted, <-rejected
	if a.Code != 200 || b.Code != 404 {
		t.Fatalf("accept: winner %d %s, loser %d %s", a.Code, a.Body, b.Code, b.Body)
	}
	if f.eventCount("CheckoutAuthorized") != 1 {
		t.Fatal("expected exactly one checkout authorization")
	}
	var free int
	if err := f.inv.DB.QueryRow("SELECT free FROM booking.inventory_availability WHERE id=$1", f.sat).Scan(&free); err != nil || free != 0 {
		t.Fatalf("Saturday free seats: %d, error: %v", free, err)
	}
}

func TestPostgresShopDisconnectedAndReconnected(t *testing.T) {
	f := newFixture(t)
	f.wait("pair", preferences())
	f.cancel("1")
	f.cancel("2")
	old := f.only("pair")
	// Start the same API with a checkout that has no store configured.
	paidInventory := f.inv
	f.inv.AcceptsDeposits = nil
	f.mux = http.NewServeMux()
	f.inv.Register(f.mux)
	checkout.New(f.inv.DB, &f.inv).Register(f.mux)
	command := checkout.AcceptRequest{CommandID: "before-disconnect", ExpectedVersion: old.Version}
	var failure struct{ Code string }
	assertUnavailable := func() {
		t.Helper()
		f.call(f.actor, "POST", "/guest/offers/"+old.OfferID+"/accept", command, 503, &failure)
		if failure.Code != "payment_unavailable" || len(f.offers("pair")) != 0 {
			t.Fatal("disabled offer is still usable", failure)
		}
		f.free(2)
	}
	assertUnavailable()
	if err := f.inv.ReconcileWaiting(t.Context()); err != nil {
		t.Fatal(err)
	}
	assertUnavailable()
	f.exec("UPDATE booking.sessions SET deposit_per_seat=0 WHERE id=$1", f.sat)
	p := preferences()
	p.Windows[0].Weekdays = []int{6}
	p.Windows[0].EarliestLocal = "00:00"
	f.call(f.actor, "POST", "/internal/wait-requests", map[string]any{"command_id": "join-saturday", "preferences": p}, 200, nil)
	offers := f.offers("pair")
	if len(offers) != 1 || offers[0].SessionID != f.sat || offers[0].DepositMinor != 0 {
		t.Fatal(offers)
	}
	var options struct{ Options []inventory.Option }
	f.call(f.actor, "POST", "/internal/tools/search_alternatives", map[string]any{"offer_id": offers[0].OfferID, "window": inventory.Window{Weekdays: []int{5}, EarliestLocal: "00:00"}, "group_size": 2}, 200, &options)
	if len(options.Options) != 0 {
		t.Fatal("unpayable alternative", options.Options)
	}
	choice := inventory.Option{SessionID: f.fri, StartsAt: old.StartsAt, Seats: 2, TotalMinor: old.TotalMinor, DepositMinor: old.DepositMinor, Currency: "RUB"}
	f.call(f.actor, "POST", "/internal/tools/switch_offer", map[string]any{"command_id": "switch", "offer_id": offers[0].OfferID, "expected_version": offers[0].Version, "chosen_option": choice}, 503, nil)
	if err := paidInventory.ReconcileWaiting(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := paidInventory.ReconcileWaiting(t.Context()); err != nil {
		t.Fatal(err)
	}
	paidMux := http.NewServeMux()
	paidInventory.Register(paidMux)
	f.mux = paidMux
	restored := f.offers("pair")
	if len(restored) != 2 || restored[0].SessionID != f.fri || restored[0].OfferID == old.OfferID || f.eventCount("OfferReady") != 3 {
		t.Fatalf("unexpected offers after reconnect: %+v", restored)
	}
}

func TestPostgresStudioQuotaLifecycle(t *testing.T) {
	f := newFixture(t)
	path := "/studio/sessions/" + f.fri + "/quota"
	act := func(action string, seats int, key string, want int) string {
		t.Helper()
		cmd := map[string]any{"action": action, "seats": seats, "command_id": key}
		if action == "book" {
			cmd["guest_name"] = "Анна"
		}
		var result struct {
			BookingID string `json:"booking_id"`
		}
		f.call(f.actor, "POST", path, cmd, want, &result)
		return result.BookingID
	}
	f.wait("pair", preferences())
	act("publish", 1, "full", 409)
	for _, suffix := range []string{"1", "2"} {
		if err := f.inv.Cancel(t.Context(), f.actor.StudioID, f.fri+suffix, suffix); err != nil {
			t.Fatal(err)
		}
	}
	f.free(0)
	if len(f.offers("pair")) != 0 {
		t.Fatal("unpublished seats offered")
	}
	act("publish", 2, "two", 200)
	act("publish", 2, "two", 200)
	act("withdraw", 1, "two", 409)
	q := f.only("pair")
	f.call(f.actor, "POST", path, map[string]any{"action": "book", "command_id": "missing-name", "seats": 1}, 400, nil)
	id := act("book", 1, "phone", 200)
	if id == "" || act("book", 1, "phone", 200) != id {
		t.Fatal("manual booking did not replay")
	}
	f.free(1)
	if len(f.offers("pair")) != 0 {
		t.Fatal("two-seat offer remained open")
	}
	f.call(f.actor, "POST", "/guest/offers/"+q.OfferID+"/accept", checkout.AcceptRequest{CommandID: "lost", ExpectedVersion: q.Version}, 409, nil)
	act("withdraw", 2, "used", 409)
	act("withdraw", 1, "one", 200)
	f.free(0)
	s, err := f.inv.Schedule(t.Context(), f.actor.StudioID)
	if err != nil || s[0].Published != 1 || s[0].Publishable != 1 || len(s[0].Bookings) != 1 || s[0].Bookings[0].GuestName != "Анна" {
		t.Fatalf("manual booking: %+v %v", s, err)
	}
	if err := f.inv.Cancel(t.Context(), f.actor.StudioID, id, "cancel-manual"); err != nil {
		t.Fatal(err)
	}
	f.free(1)
	act("publish", 1, "again", 200)
	fresh := f.only("pair")
	if fresh.OfferID == q.OfferID {
		t.Fatal("expected a fresh offer")
	}
	var held checkout.BookingStatus
	f.call(f.actor, "POST", "/guest/offers/"+fresh.OfferID+"/accept",
		checkout.AcceptRequest{CommandID: "accept-fresh", ExpectedVersion: fresh.Version}, 200, &held)
	for _, state := range []string{"held", "confirmed"} {
		if state == "confirmed" {
			f.transition(held.BookingID, true)
		}
		act("withdraw", 1, "withdraw-"+state, 409)
		act("book", 1, "book-"+state, 409)
		f.free(0)
	}
}

func TestPostgresQuotaRaceWithGuest(t *testing.T) {
	for _, action := range []string{"withdraw", "book"} {
		t.Run(action, func(t *testing.T) {
			f := newFixture(t)
			p := preferences()
			p.GroupSize = 1
			f.wait("pair", p)
			f.cancel("1")
			q := f.only("pair")
			path := "/studio/sessions/" + f.fri + "/quota"
			cmd := map[string]any{"command_id": "admin", "action": action, "seats": 1}
			if action == "book" {
				cmd["guest_name"] = "Ирина"
			}
			raw, err := json.Marshal(cmd)
			if err != nil {
				t.Fatal(err)
			}
			start := make(chan struct{})
			admin := make(chan *httptest.ResponseRecorder, 1)
			guest := make(chan *httptest.ResponseRecorder, 1)
			go func() { <-start; admin <- serve(f.mux, f.actor, "POST", path, raw) }()
			go func() {
				<-start
				guest <- serve(f.mux, f.actor, "POST", "/guest/offers/"+q.OfferID+"/accept", []byte(`{"command_id":"guest","expected_version":1}`))
			}()
			close(start)
			a, g := <-admin, <-guest
			if !(a.Code == 200 && g.Code == 409 || a.Code == 409 && g.Code == 200) {
				t.Fatalf("race: admin %d %s, guest %d %s", a.Code, a.Body, g.Code, g.Body)
			}
			f.free(0)
			f.call(f.actor, "POST", path, map[string]any{"command_id": "extra", "action": "withdraw", "seats": 1}, 409, nil)
			if g.Code == 200 {
				if f.eventCount("CheckoutAuthorized") != 1 {
					t.Fatal("hold missing checkout")
				}
			} else if f.eventCount("CheckoutAuthorized") != 0 {
				t.Fatal("checkout created for lost race")
			}
		})
	}
}
