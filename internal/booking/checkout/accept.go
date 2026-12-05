package checkout

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"

	"freeslot.local/app/internal/booking/checkout/core"
	"freeslot.local/app/internal/booking/inventory"
	outbox "freeslot.local/app/internal/booking/platform"
	"freeslot.local/app/internal/events"
	"freeslot.local/app/internal/platform"
)

func (c Checkout) accept(w http.ResponseWriter, r *http.Request, a platform.Actor) {
	var input AcceptRequest
	if !platform.Read(w, r, &input) {
		return
	}
	if input.CommandID == "" || input.ExpectedVersion < 1 {
		platform.Error(w, 400, "validation_failed", "Нужны command_id и положительная expected_version.")
		return
	}
	b, err := c.acceptOffer(r.Context(), a, r.PathValue("id"), input)
	switch {
	case err == nil:
		platform.JSON(w, 200, b)
	case errors.Is(err, inventory.ErrCommandConflict):
		platform.Error(w, 409, "command_conflict", "Ключ уже использован для другой команды.")
	case errors.Is(err, inventory.ErrOfferNotFound):
		platform.Error(w, 404, "not_found", "Предложение не найдено.")
	case errors.Is(err, core.ErrPaymentService), errors.Is(err, inventory.ErrDepositsUnavailable):
		platform.Error(w, 503, "payment_unavailable", "Студия пока не принимает предоплату. Ваша заявка остаётся в очереди.")
	case errors.Is(err, inventory.ErrOfferExpired), errors.Is(err, core.ErrOfferExpired):
		platform.Error(w, 409, "offer_expired", "Срок предложения истёк.")
	case errors.Is(err, inventory.ErrStaleVersion):
		platform.Error(w, 409, "stale_version", "Условия предложения изменились.")
	case errors.Is(err, inventory.ErrPlacesUnavailable):
		platform.Error(w, 409, "places_unavailable", "Свободных мест для группы уже нет.")
	default:
		platform.DBError(w, err)
	}
}

func (c Checkout) acceptOffer(ctx context.Context, actor platform.Actor, offerID string, input AcceptRequest) (BookingStatus, error) {
	var b BookingStatus
	tx, err := c.db.BeginTx(ctx, nil)
	if err != nil {
		return b, err
	}
	defer tx.Rollback()

	// Lock commands and offers in the same order, in distinct lock namespaces.
	// This also serializes two different command IDs racing for one offer.
	if _, err := tx.ExecContext(ctx, "SELECT pg_advisory_xact_lock(1,hashtext($1))", input.CommandID); err != nil {
		return b, err
	}
	if _, err := tx.ExecContext(ctx, "SELECT pg_advisory_xact_lock(2,hashtext($1))", offerID); err != nil {
		return b, err
	}

	const statusCols = "o.id,o.offer_id,o.status,COALESCE((o.accepted_quote->>'version')::bigint,0)"
	var version int
	err = tx.QueryRowContext(ctx, "SELECT "+statusCols+` FROM booking.orders o
		JOIN booking.accept_commands a ON a.booking_id=o.id
		WHERE a.studio_id=$1 AND a.guest_id=$2 AND a.command_id=$3`,
		actor.StudioID, actor.GuestID, input.CommandID).Scan(&b.BookingID, &b.OfferID, &b.Status, &version)
	if err == nil {
		if b.OfferID != offerID || version != input.ExpectedVersion {
			return b, inventory.ErrCommandConflict
		}
		return b, tx.Commit()
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return b, err
	}

	err = tx.QueryRowContext(ctx, "SELECT "+statusCols+` FROM booking.orders o
		WHERE o.studio_id=$1 AND o.guest_id=$2 AND o.offer_id=$3`,
		actor.StudioID, actor.GuestID, offerID).Scan(&b.BookingID, &b.OfferID, &b.Status, &version)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		b = BookingStatus{BookingID: rand.Text(), OfferID: offerID, Status: "AWAITING_PAYMENT"}
		if err := c.holdAndRecord(ctx, tx, actor, &b, input.ExpectedVersion); err != nil {
			return b, err
		}
	case err != nil:
		return b, err
	case version != input.ExpectedVersion:
		return b, inventory.ErrStaleVersion
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO booking.accept_commands(studio_id,guest_id,command_id,booking_id) VALUES ($1,$2,$3,$4)`, actor.StudioID, actor.GuestID, input.CommandID, b.BookingID)
	if err != nil {
		return b, err
	}
	return b, tx.Commit()
}

func (c Checkout) holdAndRecord(ctx context.Context, tx *sql.Tx, actor platform.Actor, b *BookingStatus, version int) error {
	q, err := c.inventory.HoldOffer(ctx, tx, actor, b.OfferID, version, b.BookingID)
	if err != nil {
		return err
	}
	if q.OfferID != b.OfferID || q.Version != version || q.SessionID == "" || q.StartsAt == "" || q.ValidUntil == "" ||
		q.Seats < 1 || q.Currency != "RUB" ||
		q.DepositMinor < 0 || q.DepositMinor > q.TotalMinor {
		return fmt.Errorf("invalid inventory quote for offer %s", b.OfferID)
	}
	snapshot, err := json.Marshal(q)
	if err != nil {
		return err
	}
	if q.DepositMinor == 0 {
		if err := c.inventory.ConfirmHold(ctx, tx, b.BookingID); err != nil {
			return err
		}
		b.Status = core.Confirmed
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO booking.orders
		(id,studio_id,guest_id,offer_id,status,seats,total_minor,accepted_quote)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8)`, b.BookingID, actor.StudioID, actor.GuestID, b.OfferID, b.Status, q.Seats, q.TotalMinor, string(snapshot))
	if err != nil {
		return err
	}
	eventType := "BookingConfirmed"
	var data any = b
	if q.DepositMinor > 0 {
		if err := c.trackPayment(ctx, tx, actor, b.BookingID, q); err != nil {
			return err
		}
		eventType = "CheckoutAuthorized"
		data = map[string]any{"booking_id": b.BookingID, "offer_id": b.OfferID, "deposit_minor": q.DepositMinor, "currency": q.Currency}
	}
	payload, err := json.Marshal(data)
	if err != nil {
		return err
	}
	return outbox.Append(ctx, tx, events.Event{EventID: rand.Text(), Type: eventType, StudioID: actor.StudioID, GuestID: actor.GuestID, AggregateID: b.BookingID, Version: 1, Payload: payload})
}
