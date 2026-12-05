package inventory

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"freeslot.local/app/internal/platform"
)

var (
	ErrDepositsUnavailable = errors.New("studio does not accept deposits")
	ErrOfferExpired        = errors.New("offer expired")
	ErrStaleVersion        = errors.New("offer version changed")
	ErrPlacesUnavailable   = errors.New("not enough places")
	ErrOfferNotFound       = errors.New("offer not found for this guest")
)

type offer struct {
	Quote
	request, service, status string
	position                 int64
	expired                  bool
}

const offerColumns = `o.id,o.version,o.session_id,o.starts_at,o.seats,o.total_minor,o.deposit_minor,o.valid_until`

type scanner interface{ Scan(...any) error }

func scanOffer(row scanner, extra ...any) (Quote, error) {
	var q Quote
	var starts, until time.Time
	fields := []any{&q.OfferID, &q.Version, &q.SessionID, &starts, &q.Seats, &q.TotalMinor, &q.DepositMinor, &until}
	err := row.Scan(append(fields, extra...)...)
	q.StartsAt, q.ValidUntil, q.Currency = stamp(starts), stamp(until), "RUB"
	return q, err
}

func (i Inventory) activeOffer(ctx context.Context, tx *sql.Tx, actor platform.Actor, id string, version int) (offer, error) {
	var o offer
	var changed bool
	row := tx.QueryRowContext(ctx, `SELECT `+offerColumns+`,r.id,o.service_id,r.queue_position,o.status,
 o.valid_until<=statement_timestamp(), `+changedTerms+` FROM booking.offers o
 JOIN booking.sessions s ON s.id=o.session_id JOIN booking.wait_requests r ON r.id=o.request_id
 WHERE o.id=$1 AND r.studio_id=$2 AND r.guest_id=$3 FOR UPDATE OF s,o`, id, actor.StudioID, actor.GuestID)
	q, err := scanOffer(row, &o.request, &o.service, &o.position, &o.status, &o.expired, &changed)
	o.Quote = q
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return o, ErrOfferNotFound
	case err != nil:
		return o, err
	case q.DepositMinor > 0 && (o.status == "open" || o.status == "stale") && !i.acceptsDeposits(actor.StudioID):
		return o, ErrDepositsUnavailable
	case version != 0 && q.Version != version, o.status == "replaced", o.status == "stale":
		return o, ErrStaleVersion
	case o.status == "expired" || o.expired:
		return o, ErrOfferExpired
	case o.status != "open":
		return o, ErrPlacesUnavailable
	case changed:
		return o, ErrStaleVersion
	}
	return o, nil
}

func (i Inventory) HoldOffer(ctx context.Context, tx *sql.Tx, actor platform.Actor, id string, version int, bookingID string) (Quote, error) {
	if err := lockStudio(ctx, tx, actor.StudioID); err != nil {
		return Quote{}, err
	}
	if version < 1 {
		return Quote{}, ErrStaleVersion
	}
	o, err := i.activeOffer(ctx, tx, actor, id, version)
	if err != nil {
		return Quote{}, err
	}
	// The session is locked and its terms checked by activeOffer. If capacity
	// shrank, preserve the turns of guests ahead of this request.
	var available int
	err = tx.QueryRowContext(ctx, `SELECT a.free - COALESCE((SELECT sum(p.seats) FROM booking.offers p
 JOIN booking.wait_requests r ON r.id=p.request_id WHERE p.session_id=a.id AND p.status='open'
 AND p.valid_until>statement_timestamp() AND r.queue_position<$2),0)
 FROM booking.inventory_availability a WHERE a.id=$1`, o.SessionID, o.position).Scan(&available)
	if err != nil {
		return Quote{}, err
	}
	if available < o.Seats {
		return Quote{}, ErrPlacesUnavailable
	}
	res, err := tx.ExecContext(ctx, `UPDATE booking.offers SET status='held',booking_id=$2 WHERE id=$1 AND valid_until>statement_timestamp()`, id, bookingID)
	if err != nil {
		return Quote{}, err
	}
	n, err := res.RowsAffected()
	if err == nil && n == 0 {
		return Quote{}, ErrOfferExpired
	}
	return o.Quote, err
}

func (i Inventory) ConfirmHold(ctx context.Context, tx *sql.Tx, bookingID string) error {
	return i.finishHold(ctx, tx, bookingID, "confirmed")
}

func (i Inventory) ReleaseHold(ctx context.Context, tx *sql.Tx, bookingID string) error {
	return i.finishHold(ctx, tx, bookingID, "released")
}

func (i Inventory) finishHold(ctx context.Context, tx *sql.Tx, id, target string) error {
	var studio string
	err := tx.QueryRowContext(ctx, `SELECT r.studio_id FROM booking.offers o JOIN booking.wait_requests r ON r.id=o.request_id
 WHERE booking_id=$1`, id).Scan(&studio)
	if err != nil {
		return err
	}
	if err := lockStudio(ctx, tx, studio); err != nil {
		return err
	}
	var status string
	if err := tx.QueryRowContext(ctx, "SELECT status FROM booking.offers WHERE booking_id=$1 FOR UPDATE", id).Scan(&status); err != nil {
		return err
	}
	if status == target {
		return nil
	}
	if status != "held" {
		return ErrCommandConflict
	}
	if _, err := tx.ExecContext(ctx, "UPDATE booking.offers SET status=$2 WHERE booking_id=$1", id, target); err != nil {
		return err
	}
	if target == "released" {
		return i.matchStudio(ctx, tx, studio)
	}
	return nil
}
