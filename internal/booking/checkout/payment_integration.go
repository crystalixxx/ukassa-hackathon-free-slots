package checkout

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"os"
	"strings"
	"time"

	"freeslot.local/app/contracts"
	"freeslot.local/app/internal/booking/checkout/core"
	"freeslot.local/app/internal/booking/checkout/yookassa"
	"freeslot.local/app/internal/booking/inventory"
	outbox "freeslot.local/app/internal/booking/platform"
	"freeslot.local/app/internal/events"
	"freeslot.local/app/internal/platform"
)

// EnablePayments connects Checkout to the configured studio's shop.
func (c *Checkout) EnablePayments() error {
	token := strings.TrimSpace(os.Getenv("YOOKASSA_MCP_TOKEN"))
	if token == "" {
		return nil
	}
	client, err := yookassa.New(yookassa.Config{Token: token, GatewayID: os.Getenv("YOOKASSA_MCP_GATEWAY_ID")})
	if err != nil {
		return err
	}
	c.payments, err = core.New(c.db, paymentHolds{c.inventory}, paymentEvents{}, core.Config{
		StudioStores: map[string]string{platform.Env("YOOKASSA_STUDIO_ID", platform.DemoActor.StudioID): "yookassa-hackathon"},
		Providers:    map[string]core.PaymentProvider{"yookassa-hackathon": client},
		HoldDuration: 15 * time.Minute, PollInterval: 10 * time.Second, CallTimeout: 15 * time.Second,
	})
	return err
}

func (c Checkout) RunPayments(ctx context.Context) {
	if c.payments == nil {
		return
	}
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for ctx.Err() == nil {
		if err := c.payments.RunDue(ctx, 32); err != nil && ctx.Err() == nil {
			log.Printf("checkout payments: %v", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func (c Checkout) trackPayment(ctx context.Context, tx *sql.Tx, a platform.Actor, id string, q inventory.Quote) error {
	if c.payments == nil || q.DepositMinor == 0 || !c.payments.TracksStudio(a.StudioID) {
		return nil
	}
	start, err := time.Parse(time.RFC3339, q.StartsAt)
	if err != nil {
		return err
	}
	expiry, err := time.Parse(time.RFC3339, q.ValidUntil)
	if err != nil {
		return err
	}
	return c.payments.Track(ctx, tx, core.Actor(a), id, contracts.Quote{
		OfferID: q.OfferID, Version: q.Version, Activity: q.SessionID,
		StartsAt: start, PartySize: q.Seats, TotalMinor: q.TotalMinor,
		DepositMinor: q.DepositMinor, Currency: q.Currency, ExpiresAt: expiry,
	})
}

func (c Checkout) paymentTool(issue bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if c.payments == nil {
			platform.Pending(w, r)
			return
		}
		var input struct {
			BookingID string `json:"booking_id"`
			CommandID string `json:"command_id,omitempty"`
		}
		if !platform.Read(w, r, &input) {
			return
		}
		actor := core.Actor{StudioID: r.Header.Get("X-Studio-ID"), GuestID: r.Header.Get("X-Guest-ID")}
		if strings.TrimSpace(input.BookingID) == "" || (issue && strings.TrimSpace(input.CommandID) == "") ||
			actor.StudioID == "" || actor.GuestID == "" {
			platform.Error(w, 400, "validation_failed", "Нужны данные брони и гостя.")
			return
		}
		var b contracts.Booking
		var err error
		if issue {
			b, err = c.payments.Issue(r.Context(), actor, input.BookingID)
		} else {
			b, err = c.payments.Check(r.Context(), actor, input.BookingID)
		}
		switch {
		case errors.Is(err, core.ErrNotFound):
			platform.Error(w, 404, "not_found", "Платёжная операция не найдена.")
		case err != nil:
			platform.DBError(w, err)
		default:
			invoice := invoiceView(b)
			if invoice == nil {
				platform.Error(w, 404, "not_found", "Счёт пока не выставлен.")
				return
			}
			platform.JSON(w, 200, invoice)
		}
	}
}

func invoiceView(b contracts.Booking) *Invoice {
	if b.InvoiceStatus == "" {
		return nil
	}
	return &Invoice{BookingID: b.ID, State: b.InvoiceStatus, InvoiceID: b.InvoiceID,
		URL: b.PaymentURL, AmountMinor: b.Quote.DepositMinor, Currency: b.Quote.Currency}
}

type paymentEvents struct{}

func (paymentEvents) Append(ctx context.Context, tx *sql.Tx, e contracts.Event) error {
	var b contracts.Booking
	if err := json.Unmarshal(e.Payload, &b); err != nil {
		return err
	}
	invoice := invoiceView(b)
	var payload any = BookingStatus{BookingID: b.ID, OfferID: b.Quote.OfferID, Status: b.Status, Invoice: invoice}
	if e.Type == "InvoiceReady" {
		if invoice == nil || invoice.URL == "" {
			return nil
		}
		payload = invoice
	}
	data, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	return outbox.Append(ctx, tx, events.Event{EventID: e.ID, Type: e.Type, StudioID: e.StudioID,
		GuestID: e.GuestID, AggregateID: e.AggregateID, Version: e.Version, Payload: data})
}

type paymentHolds struct{ inventory InventoryPort }

func (p paymentHolds) HoldOffer(context.Context, *sql.Tx, core.Actor, string, int, string) (contracts.Quote, error) {
	return contracts.Quote{}, errors.New("shared Checkout owns offer acceptance")
}

func (p paymentHolds) ConfirmHold(ctx context.Context, tx *sql.Tx, id string) error {
	if err := p.inventory.ConfirmHold(ctx, tx, id); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, `UPDATE booking.orders SET status='CONFIRMED',
		received_deposit_minor=(accepted_quote->>'deposit_minor')::bigint WHERE id=$1`, id)
	return err
}

func (p paymentHolds) ReleaseHold(ctx context.Context, tx *sql.Tx, id string) error {
	if err := p.inventory.ReleaseHold(ctx, tx, id); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, `UPDATE booking.orders SET status='CANCELED' WHERE id=$1`, id)
	return err
}
