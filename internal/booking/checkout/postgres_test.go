package checkout

import (
	"context"
	"crypto/rand"
	"database/sql"
	"errors"
	"os"
	"sync/atomic"
	"testing"
	"time"

	"freeslot.local/app/internal/booking/inventory"
	"freeslot.local/app/internal/platform"
)

// Run against a migrated, disposable Booking database, without a running worker.
func TestPostgresConcurrentAccept(t *testing.T) {
	dsn := os.Getenv("BOOKING_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("set BOOKING_TEST_DATABASE_URL to run against PostgreSQL")
	}
	db, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	actor := platform.Actor{StudioID: "test-" + rand.Text(), GuestID: "guest"}
	offer := "offer-" + rand.Text()
	var holds atomic.Int32
	inv := fakeInventory{hold: func(ctx context.Context, tx *sql.Tx, a platform.Actor, id string, v int, booking string) (inventory.Quote, error) {
		holds.Add(1)
		_, err := tx.ExecContext(ctx, "INSERT INTO booking.sessions (id,studio_id,starts_at,capacity) VALUES ($1,$2,now(),1)", booking, a.StudioID)
		if err != nil {
			return inventory.Quote{}, err
		}
		if id != offer {
			return inventory.Quote{}, inventory.ErrPlacesUnavailable
		}
		return inventory.Quote{OfferID: offer, Version: v, SessionID: "fri", StartsAt: time.Now().Add(time.Hour).Format(time.RFC3339), ValidUntil: time.Now().Add(time.Minute).Format(time.RFC3339), Seats: 2, TotalMinor: 500000, DepositMinor: 100000, Currency: "RUB"}, nil
	}}
	module := New(db, inv)
	t.Setenv("YOOKASSA_MCP_TOKEN", "test-token")
	t.Setenv("YOOKASSA_STUDIO_ID", actor.StudioID)
	if err := module.EnablePayments(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		for _, query := range []string{"DELETE FROM booking.outbox WHERE event->>'studio_id'=$1", "DELETE FROM booking.checkout_invoices WHERE booking_id IN (SELECT id FROM booking.checkout_orders WHERE studio_id=$1)", "DELETE FROM booking.checkout_consents WHERE booking_id IN (SELECT id FROM booking.checkout_orders WHERE studio_id=$1)", "DELETE FROM booking.checkout_orders WHERE studio_id=$1", "DELETE FROM booking.accept_commands WHERE studio_id=$1", "DELETE FROM booking.orders WHERE studio_id=$1", "DELETE FROM booking.sessions WHERE studio_id=$1"} {
			if _, err := db.Exec(query, actor.StudioID); err != nil {
				t.Error(err)
			}
		}
	}()

	type result struct {
		booking BookingStatus
		err     error
	}
	results := make(chan result, 3)
	for _, id := range []string{"key-a", "key-a", "key-b"} {
		go func() {
			b, err := module.acceptOffer(ctx, actor, offer, AcceptRequest{id, 1})
			results <- result{b, err}
		}()
	}
	var bookingID string
	for range 3 {
		r := <-results
		if r.err != nil {
			t.Error(r.err)
			continue
		}
		if bookingID == "" {
			bookingID = r.booking.BookingID
		}
		if r.booking.BookingID != bookingID || r.booking.Status != "AWAITING_PAYMENT" {
			t.Errorf("different booking: %+v", r.booking)
		}
	}
	if holds.Load() != 1 {
		t.Fatalf("HoldOffer called %d times", holds.Load())
	}
	if _, err := module.acceptOffer(ctx, actor, offer, AcceptRequest{"key-a", 2}); !errors.Is(err, inventory.ErrCommandConflict) {
		t.Fatalf("key conflict: %v", err)
	}
	if _, err := module.acceptOffer(ctx, actor, offer, AcceptRequest{"key-c", 2}); !errors.Is(err, inventory.ErrStaleVersion) {
		t.Fatalf("version conflict: %v", err)
	}
	if _, err := module.acceptOffer(ctx, actor, offer+"-full", AcceptRequest{"key-c", 1}); !errors.Is(err, inventory.ErrPlacesUnavailable) {
		t.Fatalf("expected rollback: %v", err)
	}
	for query, want := range map[string]int{
		"SELECT count(*) FROM booking.orders WHERE studio_id=$1 AND accepted_quote->>'version'='1'":                                                                1,
		"SELECT count(*) FROM booking.accept_commands WHERE studio_id=$1":                                                                                          2,
		"SELECT count(*) FROM booking.outbox WHERE event->>'studio_id'=$1 AND event->>'type'='CheckoutAuthorized' AND event->'payload'->>'deposit_minor'='100000'": 1,
		"SELECT count(*) FROM booking.sessions WHERE studio_id=$1":                                                                                                 1,
	} {
		var got int
		if err := db.QueryRowContext(ctx, query, actor.StudioID).Scan(&got); err != nil || got != want {
			t.Errorf("%s: got %d want %d, err %v", query, got, want, err)
		}
	}
}
