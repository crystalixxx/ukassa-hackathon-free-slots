package checkout

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"freeslot.local/app/internal/booking/inventory"
	"freeslot.local/app/internal/platform"
	"github.com/DATA-DOG/go-sqlmock"
)

type fakeInventory struct {
	InventoryPort // Only HoldOffer should be called by accept.
	hold          func(context.Context, *sql.Tx, platform.Actor, string, int, string) (inventory.Quote, error)
}

func (f fakeInventory) HoldOffer(ctx context.Context, tx *sql.Tx, a platform.Actor, offer string, version int, booking string) (inventory.Quote, error) {
	return f.hold(ctx, tx, a, offer, version, booking)
}

func TestAcceptUsesInventoryTransaction(t *testing.T) {
	for _, test := range []struct {
		name       string
		holdError  error
		writeFails bool
		wantStatus int
	}{
		{"accepted", nil, false, 200},
		{"unavailable", inventory.ErrPlacesUnavailable, false, 409},
		{"outbox failure", nil, true, 500},
		{"payment unavailable", nil, false, 503},
	} {
		t.Run(test.name, func(t *testing.T) {
			db, mock, err := sqlmock.New()
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			mock.ExpectBegin()
			mock.ExpectExec("SELECT pg_advisory_xact_lock").WithArgs("command").WillReturnResult(sqlmock.NewResult(0, 1))
			mock.ExpectExec("SELECT pg_advisory_xact_lock").WithArgs("offer").WillReturnResult(sqlmock.NewResult(0, 1))
			for _, table := range []string{"JOIN booking.accept_commands", "WHERE o.studio_id"} {
				mock.ExpectQuery(table).WillReturnRows(sqlmock.NewRows([]string{"id", "offer_id", "status", "version"}))
			}
			// A write by the Inventory fake must use the active Checkout transaction.
			mock.ExpectExec("test_hold").WillReturnResult(sqlmock.NewResult(0, 1))
			var heldID string
			inv := fakeInventory{hold: func(ctx context.Context, tx *sql.Tx, a platform.Actor, offer string, v int, id string) (inventory.Quote, error) {
				if tx == nil || a != platform.DemoActor || offer != "offer" || v != 3 || id == "" {
					t.Fatal("incorrect HoldOffer arguments")
				}
				if _, err := tx.ExecContext(ctx, "test_hold"); err != nil {
					t.Fatal(err)
				}
				heldID = id
				return inventory.Quote{OfferID: offer, Version: v, SessionID: "friday", StartsAt: time.Now().Add(time.Hour).Format(time.RFC3339), ValidUntil: time.Now().Add(time.Minute).Format(time.RFC3339), Seats: 2, TotalMinor: 500000, DepositMinor: 100000, Currency: "RUB"}, test.holdError
			}}
			if test.holdError == nil {
				mock.ExpectExec("INSERT INTO booking.orders").WillReturnResult(sqlmock.NewResult(0, 1))
			}
			if test.holdError == nil && test.wantStatus != 503 {
				for _, table := range []string{"checkout_orders", "checkout_consents", "checkout_invoices"} {
					mock.ExpectExec("INSERT INTO booking." + table).WillReturnResult(sqlmock.NewResult(0, 1))
				}
				appendEvent := mock.ExpectQuery("INSERT INTO booking.outbox")
				if test.writeFails {
					appendEvent.WillReturnError(errors.New("outbox failed"))
				} else {
					appendEvent.WillReturnRows(sqlmock.NewRows([]string{"same"}).AddRow(true))
					mock.ExpectExec("INSERT INTO booking.accept_commands").WillReturnResult(sqlmock.NewResult(0, 1))
				}
			}
			if test.wantStatus == 200 {
				mock.ExpectCommit()
			} else {
				mock.ExpectRollback()
			}
			mux := http.NewServeMux()
			c := New(db, inv)
			if test.wantStatus != 503 {
				t.Setenv("YOOKASSA_MCP_TOKEN", "test-token")
				t.Setenv("YOOKASSA_STUDIO_ID", platform.DemoActor.StudioID)
				if err := c.EnablePayments(); err != nil {
					t.Fatal(err)
				}
			}
			c.Register(mux)
			r := httptest.NewRequest("POST", "/guest/offers/offer/accept", strings.NewReader(`{"command_id":"command","expected_version":3}`))
			r.Header.Set("Authorization", "Bearer "+platform.GuestToken)
			w := httptest.NewRecorder()
			mux.ServeHTTP(w, r)
			if w.Code != test.wantStatus {
				t.Fatalf("HTTP %d: %s", w.Code, w.Body)
			}
			if w.Code == 200 {
				var b BookingStatus
				if err := json.Unmarshal(w.Body.Bytes(), &b); err != nil || b.BookingID != heldID || b.Status != "AWAITING_PAYMENT" {
					t.Fatalf("wrong booking: %+v, %v", b, err)
				}
			}
			if err := mock.ExpectationsWereMet(); err != nil {
				t.Fatal(err)
			}
		})
	}
}
