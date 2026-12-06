package inventory

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	outbox "freeslot.local/app/internal/booking/platform"
	"freeslot.local/app/internal/events"
)

type slot struct {
	id, service    string
	start          time.Time
	price, deposit int64
	free, offered  int
}

// Writers lock the session before reading its current terms and occupancy.
func readSlot(ctx context.Context, tx *sql.Tx, studio, id string) (slot, error) {
	var s slot
	err := tx.QueryRowContext(ctx, `SELECT s.id,s.service_id,s.starts_at,s.price_per_seat,s.deposit_per_seat,a.free,a.offered
 FROM booking.sessions s JOIN booking.inventory_availability a ON s.id=a.id
 WHERE s.studio_id=$1 AND s.id=$2 AND s.service_id IS NOT NULL AND s.starts_at>statement_timestamp()
 FOR UPDATE OF s`, studio, id).Scan(&s.id, &s.service, &s.start, &s.price, &s.deposit, &s.free, &s.offered)
	return s, err
}

func (s slot) option(seats int) Option {
	return Option{s.id, stamp(s.start), seats, s.price * int64(seats), s.deposit * int64(seats), "RUB"}
}

func stamp(t time.Time) string { return t.UTC().Format(time.RFC3339Nano) }

type candidate struct {
	request, guest string
	seats          int
}

func nextCandidate(ctx context.Context, tx *sql.Tx, studio string, s slot, before int64) (candidate, error) {
	var c candidate
	err := tx.QueryRowContext(ctx, `SELECT r.id,r.guest_id,(r.preferences->>'group_size')::int
 FROM booking.wait_requests r JOIN booking.inventory_studios st ON st.id=r.studio_id

 WHERE r.studio_id=$1 AND r.left_at IS NULL AND r.preferences->>'service_id'=$2
 AND (r.preferences->>'group_size')::int <= $3 AND (COALESCE((r.preferences->>'budget_unlimited')::boolean,false) OR (r.preferences->>'group_size')::bigint * $4::bigint <= (r.preferences->>'budget_total_minor')::bigint)
 AND booking.in_window(r.preferences->'windows',$5::timestamptz AT TIME ZONE st.timezone)
 AND ($6::bigint=0 OR r.queue_position<$6)
 AND NOT EXISTS (SELECT FROM booking.offers o WHERE o.request_id=r.id AND
     (o.status IN ('open','held','confirmed') OR (o.session_id=$7 AND o.status<>'stale')))
 ORDER BY r.queue_position LIMIT 1`, studio, s.service, s.free-s.offered, s.price, s.start, before, s.id).Scan(&c.request, &c.guest, &c.seats)
	return c, err
}

func issueOffer(ctx context.Context, tx *sql.Tx, studio string, s slot, c candidate) (Quote, error) {
	opt := s.option(c.seats)
	q := Quote{OfferID: rand.Text(), Version: 1, SessionID: s.id, StartsAt: opt.StartsAt, Seats: c.seats,
		TotalMinor: opt.TotalMinor, DepositMinor: opt.DepositMinor, Currency: opt.Currency}
	var until time.Time
	err := tx.QueryRowContext(ctx, `INSERT INTO booking.offers
 (id,request_id,session_id,starts_at,valid_until,seats,total_minor,deposit_minor,service_id,status)
 VALUES ($1,$2,$3,$4,LEAST($4,statement_timestamp()+interval '5 minutes'),$5,$6,$7,$8,'open') RETURNING valid_until`,
		q.OfferID, c.request, s.id, s.start, c.seats, q.TotalMinor, q.DepositMinor, s.service).Scan(&until)
	if err != nil {
		return Quote{}, err
	}
	q.ValidUntil = stamp(until)
	body, err := json.Marshal(q)
	if err != nil {
		return Quote{}, err
	}
	err = outbox.Append(ctx, tx, events.Event{EventID: rand.Text(), Type: "OfferReady", StudioID: studio, GuestID: c.guest, AggregateID: q.OfferID, Version: q.Version, Payload: body})
	return q, err
}

func matchSession(ctx context.Context, tx *sql.Tx, studio string, s *slot, before int64) error {
	for s.offered < s.free {
		c, err := nextCandidate(ctx, tx, studio, *s, before)
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		if _, err := issueOffer(ctx, tx, studio, *s, c); err != nil {
			return err
		}
		s.offered += c.seats
	}
	return nil
}

// A changed price invalidates the shown snapshot. A matching request may then
// receive a fresh offer with its own ID, requiring a new explicit acceptance.
const changedTerms = `(s.service_id IS DISTINCT FROM o.service_id
 OR s.starts_at<>o.starts_at OR s.price_per_seat::bigint*o.seats IS DISTINCT FROM o.total_minor
 OR s.deposit_per_seat::bigint*o.seats IS DISTINCT FROM o.deposit_minor)`

func (i Inventory) matchStudio(ctx context.Context, tx *sql.Tx, studio string) error {
	acceptsDeposits := i.acceptsDeposits(studio)
	_, err := tx.ExecContext(ctx, `UPDATE booking.offers o SET status=CASE WHEN o.deposit_minor>0 AND NOT $2 THEN 'stale'
 WHEN o.valid_until<=statement_timestamp() THEN 'expired' ELSE 'stale' END
 FROM booking.sessions s WHERE s.id=o.session_id
 AND s.studio_id=$1 AND o.status='open' AND (o.valid_until<=statement_timestamp() OR `+changedTerms+` OR (o.deposit_minor>0 AND NOT $2))`, studio, acceptsDeposits)
	if err != nil {
		return err
	}
	rows, err := tx.QueryContext(ctx, `SELECT id FROM booking.sessions WHERE studio_id=$1 AND service_id IS NOT NULL
 AND starts_at>statement_timestamp() AND (deposit_per_seat=0 OR $2) ORDER BY starts_at,id FOR UPDATE`, studio, acceptsDeposits)
	if err != nil {
		return err
	}
	ids, err := stringRows(rows)
	if err != nil {
		return err
	}
	for _, id := range ids {
		s, err := readSlot(ctx, tx, studio, id)
		if errors.Is(err, sql.ErrNoRows) {
			continue
		}
		if err != nil {
			return err
		}
		if err = matchSession(ctx, tx, studio, &s, 0); err != nil {
			return err
		}
	}
	return nil
}

func stringRows(rows *sql.Rows) ([]string, error) {
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

// RefreshDue is safe to retry after downtime and to run in multiple workers.
// Only unanswered offers are expired here. Checkout decides when to release a hold.
func (i Inventory) RefreshDue(ctx context.Context) error {
	rows, err := i.DB.QueryContext(ctx, `SELECT DISTINCT s.studio_id FROM booking.offers o
 JOIN booking.sessions s ON s.id=o.session_id
 WHERE o.status='open' AND (o.valid_until<=statement_timestamp() OR `+changedTerms+`) ORDER BY s.studio_id`)
	if err != nil {
		return err
	}
	return i.matchStudios(ctx, rows)
}

// ReconcileWaiting resumes queued requests after a change to the configured shop.
func (i Inventory) ReconcileWaiting(ctx context.Context) error {
	rows, err := i.DB.QueryContext(ctx, `SELECT DISTINCT r.studio_id FROM booking.wait_requests r
 WHERE r.left_at IS NULL AND NOT EXISTS (SELECT FROM booking.offers o WHERE o.request_id=r.id AND o.status IN ('confirmed','held')) ORDER BY r.studio_id`)
	if err != nil {
		return err
	}
	return i.matchStudios(ctx, rows)
}

func (i Inventory) matchStudios(ctx context.Context, rows *sql.Rows) error {
	studios, err := stringRows(rows)
	if err != nil {
		return err
	}
	for _, studio := range studios {
		if err := i.transaction(ctx, studio, func(tx *sql.Tx) error { return i.matchStudio(ctx, tx, studio) }); err != nil {
			return err
		}
	}
	return nil
}
