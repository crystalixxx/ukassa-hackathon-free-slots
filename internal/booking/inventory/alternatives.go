package inventory

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"freeslot.local/app/internal/platform"
)

type Option struct {
	SessionID    string `json:"session_id"`
	StartsAt     string `json:"starts_at"`
	Seats        int    `json:"seats"`
	TotalMinor   int64  `json:"total_minor"`
	DepositMinor int64  `json:"deposit_minor"`
	Currency     string `json:"currency"`
}
type searchInput struct {
	OfferID   string `json:"offer_id"`
	Window    Window `json:"window"`
	GroupSize int    `json:"group_size"`
}

func (i Inventory) search(ctx context.Context, tx *sql.Tx, a platform.Actor, _ string, input searchInput) (any, error) {
	o, err := i.activeOffer(ctx, tx, a, input.OfferID, 0)
	if err != nil {
		return nil, err
	}
	window, err := json.Marshal([]Window{input.Window})
	if err != nil {
		return nil, err
	}
	rows, err := tx.QueryContext(ctx, `SELECT s.id,s.starts_at,s.price_per_seat,s.deposit_per_seat FROM booking.sessions s
 JOIN booking.inventory_studios st ON st.id=s.studio_id JOIN booking.inventory_availability v ON v.id=s.id
 WHERE s.studio_id=$1 AND s.service_id=$2 AND s.id<>$3 AND s.starts_at>statement_timestamp()
 AND (s.deposit_per_seat=0 OR $6) AND v.free-v.offered >= $4 AND booking.in_window($5::jsonb,s.starts_at AT TIME ZONE st.timezone) ORDER BY s.starts_at,s.id`,
		a.StudioID, o.service, o.SessionID, input.GroupSize, string(window), i.acceptsDeposits(a.StudioID))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	options := []Option{}
	for rows.Next() {
		var s slot
		if err := rows.Scan(&s.id, &s.start, &s.price, &s.deposit); err != nil {
			return nil, err
		}
		options = append(options, s.option(input.GroupSize))
	}
	return map[string][]Option{"options": options}, rows.Err()
}

type switchInput struct {
	CommandID       string `json:"command_id"`
	OfferID         string `json:"offer_id"`
	ExpectedVersion int    `json:"expected_version"`
	Chosen          Option `json:"chosen_option"`
}

func (i Inventory) switchOffer(ctx context.Context, tx *sql.Tx, a platform.Actor, _ string, input switchInput) (any, error) {
	o, err := i.activeOffer(ctx, tx, a, input.OfferID, input.ExpectedVersion)
	if err != nil {
		return nil, err
	}
	chosen := input.Chosen
	if chosen.SessionID == o.SessionID {
		return nil, errInvalid
	}
	s, err := readSlot(ctx, tx, a.StudioID, chosen.SessionID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrPlacesUnavailable
	}
	if err != nil {
		return nil, err
	}
	if s.deposit > 0 && !i.acceptsDeposits(a.StudioID) {
		return nil, ErrDepositsUnavailable
	}
	if s.service != o.service || s.free-s.offered < chosen.Seats {
		return nil, ErrPlacesUnavailable
	}
	// The client echoes the shown option. Only current studio terms set the price.
	start, err := time.Parse(time.RFC3339Nano, chosen.StartsAt)
	if err != nil {
		return nil, errInvalid
	}
	chosen.StartsAt = stamp(start)
	if s.option(chosen.Seats) != chosen {
		return nil, ErrStaleVersion
	}
	// Honour earlier eligible requests before allocating the alternative.
	if err := matchSession(ctx, tx, a.StudioID, &s, o.position); err != nil {
		return nil, err
	}
	if s.free-s.offered < chosen.Seats {
		return nil, ErrPlacesUnavailable
	}
	if err := closeOffer(ctx, tx, o.OfferID, "replaced"); err != nil {
		return nil, err
	}
	q, err := issueOffer(ctx, tx, a.StudioID, s, candidate{o.request, a.GuestID, chosen.Seats})
	if err != nil {
		return nil, err
	}
	return q, i.matchStudio(ctx, tx, a.StudioID)
}

func closeOffer(ctx context.Context, tx *sql.Tx, id, status string) error {
	res, err := tx.ExecContext(ctx, "UPDATE booking.offers SET status=$2 WHERE id=$1 AND status='open' AND valid_until>statement_timestamp()", id, status)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err == nil && n == 0 {
		return ErrOfferExpired
	}
	return err
}

type declineInput struct {
	CommandID       string `json:"command_id"`
	ExpectedVersion int    `json:"expected_version"`
}

func (i Inventory) decline(ctx context.Context, tx *sql.Tx, a platform.Actor, id string, input declineInput) (any, error) {
	o, err := i.activeOffer(ctx, tx, a, id, input.ExpectedVersion)
	if err != nil {
		return nil, err
	}
	if err := closeOffer(ctx, tx, o.OfferID, "declined"); err != nil {
		return nil, err
	}
	return map[string]bool{"ok": true}, i.matchStudio(ctx, tx, a.StudioID)
}
