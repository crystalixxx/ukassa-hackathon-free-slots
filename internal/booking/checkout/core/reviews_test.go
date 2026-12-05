package core

import (
	"context"
	"crypto/rand"
	"database/sql"
	"errors"
	"os"
	"testing"
	"time"

	"freeslot.local/app/contracts"
	_ "github.com/lib/pq"
)

type recoveryInventory struct {
	InventoryPort
	confirmed, released int
}

func (i *recoveryInventory) ConfirmHold(context.Context, *sql.Tx, string) error {
	i.confirmed++
	return nil
}
func (i *recoveryInventory) ReleaseHold(context.Context, *sql.Tx, string) error {
	i.released++
	return nil
}

type recoveryProvider struct {
	creates, checks int
	invoice         Invoice
	issueErr        error
}

func (p *recoveryProvider) CreateInvoice(context.Context, InvoiceRequest) (Invoice, error) {
	p.creates++
	return p.invoice, p.issueErr
}
func (p *recoveryProvider) CheckInvoice(context.Context, string) (Invoice, error) {
	p.checks++
	return p.invoice, nil
}

type recoveryEvents struct{}

func (recoveryEvents) Append(context.Context, *sql.Tx, contracts.Event) error { return nil }

func TestPaymentIsolationAndRecovery(t *testing.T) {
	dsn := os.Getenv("BOOKING_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("requires migrated PostgreSQL")
	}
	db, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx := t.Context()
	inv := new(recoveryInventory)
	service := func(studio, store string, p *recoveryProvider) *Service {
		cfg := Config{HoldDuration: time.Hour, PollInterval: time.Minute, CallTimeout: time.Second}
		if studio != "" {
			cfg.StudioStores = map[string]string{studio: store}
			cfg.Providers = map[string]PaymentProvider{store: p}
		}
		svc, e := New(db, inv, recoveryEvents{}, cfg)
		if e != nil {
			t.Fatal(e)
		}
		return svc
	}
	for _, scenario := range []string{"offline expiry", "other studio", "rotation before issuance", "lost invoice", "legacy invoice"} {
		t.Run(scenario, func(t *testing.T) {
			a := Actor{StudioID: "audit-" + rand.Text(), GuestID: "guest"}
			id := rand.Text()
			p := new(recoveryProvider)
			store := "gateway-" + rand.Text()
			if scenario == "legacy invoice" {
				store = "yookassa-hackathon"
			}
			c := service(a.StudioID, store, p)
			tx, e := db.BeginTx(ctx, nil)
			if e != nil {
				t.Fatal(e)
			}
			defer tx.Rollback()
			q := contracts.Quote{OfferID: id, Version: 1, Activity: "class", StartsAt: time.Now().Add(time.Hour), ExpiresAt: time.Now().Add(time.Minute), PartySize: 1, TotalMinor: 200, DepositMinor: 100, Currency: "RUB"}
			if e = c.Track(ctx, tx, a, id, q); e != nil {
				t.Fatal(e)
			}
			if e = tx.Commit(); e != nil {
				t.Fatal(e)
			}
			t.Cleanup(func() {
				for _, stmt := range []string{"DELETE FROM booking.checkout_consents WHERE booking_id=$1", "DELETE FROM booking.checkout_invoices WHERE booking_id=$1", "DELETE FROM booking.checkout_orders WHERE id=$1"} {
					if _, e := db.Exec(stmt, id); e != nil {
						t.Error(e)
					}
				}
			})
			exec := func(query string) {
				t.Helper()
				if _, e := db.Exec(query, id); e != nil {
					t.Fatal(e)
				}
			}
			expire := func() {
				exec("UPDATE booking.checkout_orders SET hold_until=now()-interval '1 minute' WHERE id=$1")
				exec("UPDATE booking.checkout_invoices SET due_at=now() WHERE booking_id=$1")
			}
			if _, e = c.Issue(ctx, a, id); e != nil {
				t.Fatal(e)
			}
			switch scenario {
			case "offline expiry":
				offline := service("", "", nil)
				expire()
				if e = offline.RunDue(ctx, 128); e != nil {
					t.Fatal(e)
				}
				b, e := offline.Get(ctx, a, id)
				if e != nil || b.Status != Canceled || p.creates != 0 {
					t.Fatalf("expired: %+v %v", b, e)
				}
			case "other studio", "rotation before issuance":
				replacement := new(recoveryProvider)
				studio, key := a.StudioID, store+"-new"
				if scenario == "other studio" {
					studio += "-other"
					key = store
				}
				worker := service(studio, key, replacement)
				if e = worker.RunDue(ctx, 128); e != nil {
					t.Fatal(e)
				}
				if replacement.creates != 0 || p.creates != 0 {
					t.Fatal("issued with the wrong shop")
				}
				p.invoice = Invoice{ID: id, BookingID: id, State: InvoicePending, AmountMinor: 100, Currency: "RUB", URL: "https://example.test/pay"}
				exec("UPDATE booking.checkout_invoices SET due_at=now() WHERE booking_id=$1")
				if e = c.processDue(ctx, id); e != nil || p.creates != 1 {
					t.Fatalf("restored shop: %+v %v", p, e)
				}
			case "lost invoice", "legacy invoice":
				external := "inv-" + id
				verified := Invoice{ID: external, BookingID: id, State: InvoicePaid, AmountMinor: 100, Currency: "RUB", Payment: &Payment{ID: "paid-" + id, AmountMinor: 100, Currency: "RUB", Succeeded: true}}
				if scenario == "legacy invoice" {
					p.invoice = Invoice{ID: external, State: InvoicePending, AmountMinor: 100, Currency: "RUB", URL: "https://example.test/legacy"}
					if e = c.processDue(ctx, id); e != nil {
						t.Fatal(e)
					}
					c = service(a.StudioID, store+"-rotated", p)
					hidden, e := c.Get(ctx, a, id)
					if e != nil || hidden.PaymentURL != "" || hidden.InvoiceStatus != InvoiceReview {
						t.Fatalf("unverified old link: %+v %v", hidden, e)
					}
					p.invoice = verified
					p.invoice.BookingID = "unrelated"
					if _, e = c.Check(ctx, a, id); e != nil {
						t.Fatal(e)
					}
				} else {
					p.issueErr = errors.New("response lost after dispatch")
					if e = c.processDue(ctx, id); e == nil {
						t.Fatal("simulated failure not seen")
					}
					other := &recoveryProvider{invoice: verified}
					rotated := service(a.StudioID, store+"-other", other)
					if _, err := rotated.Reconcile(ctx, a.StudioID, id, external); !errors.Is(err, ErrPaymentService) || other.checks != 0 {
						t.Fatalf("unknown invoice verified by replacement shop: calls=%d err=%v", other.checks, err)
					}
				}
				reviews, e := c.Reviews(ctx, a.StudioID)
				if e != nil || len(reviews) != 1 || reviews[0].BookingID != id {
					t.Fatalf("reviews %v %v", reviews, e)
				}
				if _, e = c.Reconcile(ctx, "other", id, external); !errors.Is(e, ErrNotFound) {
					t.Fatalf("cross-studio: %v", e)
				}
				p.invoice = verified
				p.invoice.BookingID = "another booking"
				if _, e = c.Reconcile(ctx, a.StudioID, id, external); !errors.Is(e, ErrInvoiceMismatch) {
					t.Fatalf("wrong booking reference: %v", e)
				}
				p.invoice = verified
				p.invoice.AmountMinor++
				if _, e = c.Reconcile(ctx, a.StudioID, id, external); !errors.Is(e, ErrInvoiceMismatch) {
					t.Fatalf("wrong deposit: %v", e)
				}
				p.invoice = verified
				p.invoice.Payment = &Payment{ID: "paid-" + id, AmountMinor: 99, Currency: "RUB", Succeeded: true}
				b, e := c.Reconcile(ctx, a.StudioID, id, external)
				if e != nil || b.InvoiceStatus != InvoiceReview {
					t.Fatalf("unverified payment: %+v %v", b, e)
				}
				p.invoice = verified
				if scenario == "legacy invoice" {
					p.invoice.State = InvoiceCanceled
					p.invoice.Payment = &Payment{ID: "canceled-" + id, AmountMinor: 100, Currency: "RUB", Canceled: true}
				}
				initialConfirms, initialReleases := inv.confirmed, inv.released
				for range 2 {
					b, e := c.Reconcile(ctx, a.StudioID, id, external)
					if e != nil || (scenario == "legacy invoice" && b.Status != Canceled) || (scenario == "lost invoice" && b.Status != Confirmed) {
						t.Fatalf("reconciled: %+v %v", b, e)
					}
				}
				if inv.confirmed-initialConfirms+inv.released-initialReleases != 1 || p.creates != 1 {
					t.Fatal("duplicate settlement or invoice creation")
				}
				if rows, e := c.Reviews(ctx, a.StudioID); e != nil || len(rows) != 0 {
					t.Fatalf("settled reviews %v %v", rows, e)
				}
			}
		})
	}
}
