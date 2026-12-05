package core

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"freeslot.local/app/contracts"
)

const selectOrder = `
	SELECT o.id, o.studio_id, o.guest_id, o.store_id, o.status, o.reason,
	       o.version, o.hold_until, o.quote, COALESCE(i.status, ''), i.invoice_id,
	       i.issue_started_at, i.payment_url
	  FROM booking.checkout_orders o
	  JOIN booking.checkout_invoices i ON i.booking_id = o.id`

type order struct {
	contracts.Booking
	actor      Actor
	store      string
	version    int
	invoiceID  sql.NullString
	dispatched sql.NullTime
	invoiceURL string
}

type scanner interface{ Scan(...any) error }

func readOrder(row scanner) (order, error) {
	var o order
	var quote []byte
	err := row.Scan(&o.ID, &o.actor.StudioID, &o.actor.GuestID, &o.store, &o.Status, &o.Reason,
		&o.version, &o.HoldUntil, &quote, &o.InvoiceStatus, &o.invoiceID, &o.dispatched, &o.invoiceURL)
	if errors.Is(err, sql.ErrNoRows) {
		return o, ErrNotFound
	}
	if err != nil {
		return o, err
	}
	return o, json.Unmarshal(quote, &o.Quote)
}

func (o order) view() contracts.Booking {
	view := o.Booking
	view.InvoiceID = o.invoiceID.String
	if view.Status == AwaitingPayment && view.InvoiceStatus == InvoicePending && time.Now().Before(view.HoldUntil) {
		view.PaymentURL = o.invoiceURL
	}
	return view
}

func (s *Service) Get(ctx context.Context, actor Actor, id string) (contracts.Booking, error) {
	o, err := s.getScoped(ctx, actor, id)
	if err == nil && o.Status == AwaitingPayment && o.invoiceID.Valid && s.config.StudioStores[actor.StudioID] != o.store {
		o.InvoiceStatus = InvoiceReview
	}
	return o.view(), err
}

func (s *Service) getScoped(ctx context.Context, actor Actor, id string) (order, error) {
	if !actor.valid() {
		return order{}, ErrNotFound
	}
	return readOrder(s.db.QueryRowContext(ctx, selectOrder+` WHERE o.id=$1 AND o.studio_id=$2 AND o.guest_id=$3`,
		id, actor.StudioID, actor.GuestID))
}

func (s *Service) Accept(ctx context.Context, actor Actor, offerID string, cmd contracts.AcceptOffer) (contracts.Booking, error) {
	if !actor.valid() || len(offerID) > 200 || strings.TrimSpace(offerID) == "" ||
		len(cmd.CommandID) > 200 || strings.TrimSpace(cmd.CommandID) != cmd.CommandID ||
		cmd.CommandID == "" || cmd.Version < 1 {
		return contracts.Booking{}, ErrInvalidCommand
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return contracts.Booking{}, err
	}
	defer tx.Rollback()

	if err := advisoryLock(ctx, tx, "checkout command", actor.StudioID, actor.GuestID, cmd.CommandID); err != nil {
		return contracts.Booking{}, err
	}
	var savedID, savedOffer string
	var savedVersion int
	err = tx.QueryRowContext(ctx, `
		SELECT booking_id, offer_id, offer_version FROM booking.checkout_commands
		WHERE studio_id=$1 AND guest_id=$2 AND command_id=$3`,
		actor.StudioID, actor.GuestID, cmd.CommandID).Scan(&savedID, &savedOffer, &savedVersion)
	switch {
	case err == nil:
		if savedOffer != offerID || savedVersion != cmd.Version {
			return contracts.Booking{}, ErrCommandConflict
		}
		o, err := readOrder(tx.QueryRowContext(ctx, selectOrder+` WHERE o.id=$1`, savedID))
		return o.view(), err
	case !errors.Is(err, sql.ErrNoRows):
		return contracts.Booking{}, err
	}

	if err := advisoryLock(ctx, tx, "checkout offer", actor.StudioID, offerID); err != nil {
		return contracts.Booking{}, err
	}
	o, err := readOrder(tx.QueryRowContext(ctx, selectOrder+` WHERE o.studio_id=$1 AND o.offer_id=$2`, actor.StudioID, offerID))
	switch {
	case errors.Is(err, ErrNotFound):
		o, err = s.createOrder(ctx, tx, actor, offerID, cmd.Version)
		if err != nil {
			return contracts.Booking{}, err
		}
	case err != nil:
		return contracts.Booking{}, err
	case o.actor != actor:
		return contracts.Booking{}, ErrNotFound
	case o.Quote.Version != cmd.Version:
		return contracts.Booking{}, ErrOfferVersion
	}

	if _, err := tx.ExecContext(ctx, `INSERT INTO booking.checkout_commands
		(studio_id, guest_id, command_id, offer_id, offer_version, booking_id) VALUES ($1,$2,$3,$4,$5,$6)`,
		actor.StudioID, actor.GuestID, cmd.CommandID, offerID, cmd.Version, o.ID); err != nil {
		return contracts.Booking{}, err
	}
	if err := tx.Commit(); err != nil {
		return contracts.Booking{}, err
	}
	return o.view(), nil
}

func advisoryLock(ctx context.Context, tx *sql.Tx, parts ...string) error {
	key, err := json.Marshal(parts)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1, 0))`, string(key))
	return err
}

func (s *Service) createOrder(ctx context.Context, tx *sql.Tx, actor Actor, offerID string, version int) (order, error) {
	store := s.config.StudioStores[actor.StudioID]
	if store == "" {
		return order{}, ErrPaymentService
	}
	id := hex.EncodeToString(randBytes())
	quote, err := s.inventory.HoldOffer(ctx, tx, actor, offerID, version, id)
	if err != nil {
		return order{}, err
	}
	now := time.Now().UTC()
	if quote.OfferID != offerID || quote.Version != version || quote.PartySize < 1 ||
		quote.DepositMinor < 1 || quote.DepositMinor > quote.TotalMinor ||
		quote.Currency != "RUB" || quote.Activity == "" {
		return order{}, fmt.Errorf("invalid quote from inventory")
	}
	if !now.Before(quote.ExpiresAt) || !now.Before(quote.StartsAt) {
		return order{}, ErrOfferExpired
	}

	o := order{Booking: contracts.Booking{
		ID: id, Quote: quote, Status: AwaitingPayment,
		HoldUntil: minTime(now.Add(s.config.HoldDuration), quote.StartsAt),
	}, actor: actor, store: store, version: 1}
	if err := saveOrder(ctx, tx, o); err != nil {
		return order{}, err
	}
	return o, s.append(ctx, tx, o, "CheckoutAuthorized")
}

// Track records payment terms for a booking accepted in the caller's transaction.
// The caller owns consent and publishes CheckoutAuthorized.
func (s *Service) Track(ctx context.Context, tx *sql.Tx, actor Actor, id string, quote contracts.Quote) error {
	store := s.config.StudioStores[actor.StudioID]
	if store == "" {
		return ErrPaymentService
	}
	now := time.Now().UTC()
	if !now.Before(quote.ExpiresAt) || !now.Before(quote.StartsAt) {
		return ErrOfferExpired
	}
	return saveOrder(ctx, tx, order{Booking: contracts.Booking{
		ID: id, Quote: quote, Status: AwaitingPayment,
		HoldUntil: minTime(now.Add(s.config.HoldDuration), quote.StartsAt),
	}, actor: actor, store: store, version: 1})
}

func saveOrder(ctx context.Context, tx *sql.Tx, o order) error {
	quote := o.Quote
	snapshot, err := json.Marshal(quote)
	if err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO booking.checkout_orders
		(id, studio_id, guest_id, offer_id, store_id, quote, starts_at, hold_until, status)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9)`, o.ID, o.actor.StudioID, o.actor.GuestID, quote.OfferID,
		o.store, snapshot, quote.StartsAt, o.HoldUntil, o.Status); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO booking.checkout_consents
		(booking_id, offer_version, deposit_minor, currency) VALUES ($1,$2,$3,$4)`,
		o.ID, quote.Version, quote.DepositMinor, quote.Currency); err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO booking.checkout_invoices
		(booking_id, store_id, due_at) VALUES ($1,$2,$3)`, o.ID, o.store, o.HoldUntil)
	return err
}

func randBytes() []byte {
	var id [16]byte
	rand.Read(id[:])
	return id[:]
}

func minTime(a, b time.Time) time.Time {
	if a.Before(b) {
		return a
	}
	return b
}

func (s *Service) append(ctx context.Context, tx *sql.Tx, o order, kind string) error {
	payload, err := json.Marshal(o.view())
	if err != nil {
		return err
	}
	return s.outbox.Append(ctx, tx, contracts.Event{
		ID: hex.EncodeToString(randBytes()), Type: kind, StudioID: o.actor.StudioID,
		GuestID: o.actor.GuestID, AggregateID: o.ID, Version: o.version, Payload: payload,
	})
}

type ConfirmedBooking struct {
	ID           string
	StartsAt     time.Time
	PartySize    int
	TotalMinor   int64
	DepositMinor int64
	Currency     string
}

func (s *Service) ConfirmedBookings(ctx context.Context, studioID string, from, until time.Time) ([]ConfirmedBooking, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, starts_at, quote FROM booking.checkout_orders
		WHERE studio_id=$1 AND status='CONFIRMED' AND starts_at >= $2 AND starts_at < $3 ORDER BY starts_at, id`,
		studioID, from, until)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	result := make([]ConfirmedBooking, 0)
	for rows.Next() {
		var b ConfirmedBooking
		var raw []byte
		if err := rows.Scan(&b.ID, &b.StartsAt, &raw); err != nil {
			return nil, err
		}
		var quote contracts.Quote
		if err := json.Unmarshal(raw, &quote); err != nil {
			return nil, err
		}
		b.PartySize, b.TotalMinor, b.DepositMinor, b.Currency = quote.PartySize, quote.TotalMinor, quote.DepositMinor, quote.Currency
		result = append(result, b)
	}
	return result, rows.Err()
}
