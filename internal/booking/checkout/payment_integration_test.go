package checkout

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"freeslot.local/app/api"
	"freeslot.local/app/internal/booking/checkout/core"
	"freeslot.local/app/internal/booking/inventory"
	"freeslot.local/app/internal/platform"
	js "github.com/santhosh-tekuri/jsonschema/v6"
)

type paidProvider struct{ creates int }

func (p *paidProvider) CreateInvoice(_ context.Context, req core.InvoiceRequest) (core.Invoice, error) {
	p.creates++
	return core.Invoice{ID: req.BookingID, State: core.InvoicePending,
		AmountMinor: req.Quote.DepositMinor, Currency: "RUB", URL: "https://example.test/pay"}, nil
}

func (p *paidProvider) CheckInvoice(_ context.Context, id string) (core.Invoice, error) {
	return core.Invoice{ID: id, State: core.InvoicePaid, AmountMinor: 100000, Currency: "RUB",
		Payment: &core.Payment{ID: id, AmountMinor: 100000, Currency: "RUB", Succeeded: true}}, nil
}

type confirmableInventory struct{ fakeInventory }

func (confirmableInventory) ConfirmHold(context.Context, *sql.Tx, string) error { return nil }

func TestPostgresCheckoutPayment(t *testing.T) {
	dsn := os.Getenv("BOOKING_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("set BOOKING_TEST_DATABASE_URL to run against PostgreSQL")
	}
	db, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	actor := platform.Actor{StudioID: "test-" + rand.Text(), GuestID: "guest"}
	defer func() {
		for _, query := range []string{
			"DELETE FROM booking.outbox WHERE event->>'studio_id'=$1",
			"DELETE FROM booking.checkout_invoices WHERE booking_id IN (SELECT id FROM booking.checkout_orders WHERE studio_id=$1)",
			"DELETE FROM booking.checkout_consents WHERE booking_id IN (SELECT id FROM booking.checkout_orders WHERE studio_id=$1)",
			"DELETE FROM booking.checkout_orders WHERE studio_id=$1",
			"DELETE FROM booking.accept_commands WHERE studio_id=$1",
			"DELETE FROM booking.orders WHERE studio_id=$1",
		} {
			if _, err := db.Exec(query, actor.StudioID); err != nil {
				t.Error(err)
			}
		}
	}()
	now := time.Now().UTC()
	inv := confirmableInventory{fakeInventory{hold: func(_ context.Context, _ *sql.Tx, _ platform.Actor, id string, version int, _ string) (inventory.Quote, error) {
		return inventory.Quote{OfferID: id, Version: version, SessionID: "class", StartsAt: now.Add(time.Hour).Format(time.RFC3339),
			ValidUntil: now.Add(time.Minute).Format(time.RFC3339), Seats: 2, TotalMinor: 500000, DepositMinor: 100000, Currency: "RUB"}, nil
	}}}
	p := &paidProvider{}
	store := actor.StudioID
	c := New(db, inv)
	c.payments, err = core.New(db, paymentHolds{inv}, paymentEvents{}, core.Config{
		StudioStores: map[string]string{actor.StudioID: store}, Providers: map[string]core.PaymentProvider{store: p},
		HoldDuration: time.Minute, PollInterval: time.Hour, CallTimeout: time.Second,
	})
	if err != nil {
		t.Fatal(err)
	}
	b, err := c.acceptOffer(ctx, actor, actor.StudioID, AcceptRequest{"accept", 1})
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	c.Register(mux)
	issue := func() {
		req := httptest.NewRequest(http.MethodPost, "/internal/tools/issue_deposit_invoice",
			strings.NewReader(`{"booking_id":"`+b.BookingID+`","command_id":"one"}`))
		req.Header.Set("Authorization", "Bearer "+platform.ServiceToken())
		req.Header.Set("X-Studio-ID", actor.StudioID)
		req.Header.Set("X-Guest-ID", actor.GuestID)
		response := httptest.NewRecorder()
		mux.ServeHTTP(response, req)
		if response.Code != 200 {
			t.Fatalf("issue: %d %s", response.Code, response.Body)
		}
	}
	issue()
	issue()
	if err := c.payments.RunDue(ctx, 32); err != nil {
		t.Fatal(err)
	}
	if err := c.payments.RunDue(ctx, 32); err != nil {
		t.Fatal(err)
	}
	result, err := c.Results(ctx, actor.StudioID)
	if err != nil || result.Seats != 2 || result.Bookings != 1 || result.Value != 500000 || result.Deposits != 100000 || p.creates != 1 {
		t.Fatalf("invalid result: %+v, %d creates, %v", result, p.creates, err)
	}
	rows, err := db.QueryContext(ctx, "SELECT event FROM booking.outbox WHERE event->>'studio_id'=$1 ORDER BY seq", actor.StudioID)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	doc, err := js.UnmarshalJSON(strings.NewReader(api.OpenAPI))
	if err != nil {
		t.Fatal(err)
	}
	compiler := js.NewCompiler()
	compiler.AssertFormat()
	const resource = "urn:freeslot:openapi"
	if err := compiler.AddResource(resource, doc); err != nil {
		t.Fatal(err)
	}
	schema, err := compiler.Compile(resource + "#/components/schemas/Event")
	if err != nil {
		t.Fatal(err)
	}
	count := 0
	for rows.Next() {
		var raw []byte
		var event any
		if err := rows.Scan(&raw); err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(raw, &event); err != nil {
			t.Fatal(err)
		}
		if err := schema.Validate(event); err != nil {
			t.Fatal(err)
		}
		count++
	}
	if err := rows.Err(); err != nil || count != 3 {
		t.Fatalf("expected three valid events, got %d: %v", count, err)
	}
}
