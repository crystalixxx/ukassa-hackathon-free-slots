package inventory

import (
	"context"
	"database/sql"
	"errors"
	"net/http"

	"freeslot.local/app/internal/platform"
	js "github.com/santhosh-tekuri/jsonschema/v6"
)

var errAlreadyWaiting = errors.New("guest has an editable request")

type offerState struct {
	OfferID   string `json:"offer_id"`
	RequestID string `json:"request_id"`
	Status    string `json:"status"`
	BookingID string `json:"booking_id,omitempty"`
}

type guestWaitlist struct {
	CanLeave bool          `json:"can_leave"`
	Services []Service     `json:"services"`
	Requests []WaitRequest `json:"requests"`
	Offers   []offerState  `json:"offer_states"`
	Timezone string        `json:"timezone"`
}

func (i Inventory) registerGuestWaitlist(mux *http.ServeMux, c *js.Compiler) {
	registerInput(mux, i, c, "POST /guest/wait-requests", true, i.createGuestRequest)
	registerInput(mux, i, c, "PATCH /guest/wait-requests/{id}", true, i.saveRequest)
	registerInput(mux, i, c, "POST /guest/waitlist/leave", true, i.leaveWaitlist)
	registerInput(mux, i, c, "POST /internal/waitlist/leave", true, i.leaveWaitlist)
	mux.HandleFunc("GET /guest/wait-requests", i.authorized("/guest/wait-requests", func(w http.ResponseWriter, r *http.Request, a platform.Actor) {
		w.Header().Set("Cache-Control", "no-store")
		result, err := i.readGuestWaitlist(r.Context(), a)
		respond(w, result, err)
	}))
}

func (i Inventory) readGuestWaitlist(ctx context.Context, a platform.Actor) (guestWaitlist, error) {
	var result guestWaitlist
	tx, err := i.DB.BeginTx(ctx, &sql.TxOptions{ReadOnly: true, Isolation: sql.LevelRepeatableRead})
	if err != nil {
		return result, err
	}
	defer tx.Rollback()
	data, err := i.guestPreferences(ctx, tx, a)
	if err != nil {
		return result, err
	}
	result = guestWaitlist{CanLeave: len(data.Requests) > 0, Requests: data.Requests, Services: data.Services, Timezone: data.Timezone, Offers: []offerState{}}
	rows, err := tx.QueryContext(ctx, `SELECT o.id,o.request_id,COALESCE(o.booking_id,''),r.left_at IS NULL,
  CASE WHEN r.left_at IS NOT NULL AND o.status IN ('stale','open') THEN 'left'
       WHEN o.status IN ('open','stale') AND o.deposit_minor>0 AND NOT $3 THEN 'payment_unavailable'
       WHEN o.status='open' AND o.valid_until<=statement_timestamp() THEN 'expired'
       WHEN o.status='open' AND `+changedTerms+` THEN 'stale'
       ELSE o.status END
 FROM booking.offers o JOIN booking.wait_requests r ON r.id=o.request_id JOIN booking.sessions s ON s.id=o.session_id
 WHERE r.studio_id=$1 AND r.guest_id=$2 ORDER BY r.queue_position,o.id`, a.StudioID, a.GuestID, data.AcceptsDeposits)
	if err != nil {
		return result, err
	}
	defer rows.Close()
	for rows.Next() {
		var offer offerState
		var subscribed bool
		if err := rows.Scan(&offer.OfferID, &offer.RequestID, &offer.BookingID, &subscribed, &offer.Status); err != nil {
			return result, err
		}
		result.CanLeave = result.CanLeave || (subscribed && offer.Status == "held")
		result.Offers = append(result.Offers, offer)
	}
	if err := rows.Err(); err != nil {
		return result, err
	}
	return result, tx.Commit()
}

// The self-service form edits an existing request. Reopening it in another tab
// while an earlier creation is still in flight cannot add a second queue entry.
func (i Inventory) createGuestRequest(ctx context.Context, tx *sql.Tx, a platform.Actor, id string, input changeRequest) (any, error) {
	var exists bool
	err := tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT FROM booking.wait_requests r
 WHERE r.studio_id=$1 AND r.guest_id=$2 AND r.left_at IS NULL AND NOT EXISTS
 (SELECT FROM booking.offers o WHERE o.request_id=r.id AND o.status IN ('held','confirmed')))`, a.StudioID, a.GuestID).Scan(&exists)
	if err != nil {
		return nil, err
	}
	if exists {
		return nil, errAlreadyWaiting
	}
	return i.saveRequest(ctx, tx, a, id, input)
}

type leaveCommand struct {
	CommandID string `json:"command_id"`
}

func (i Inventory) leaveWaitlist(ctx context.Context, tx *sql.Tx, a platform.Actor, _ string, _ leaveCommand) (any, error) {
	// Mark all current requests, including held ones, so expiring a reserve
	// cannot re-enrol a guest who has left. Existing bookings keep their status.
	if _, err := tx.ExecContext(ctx, "UPDATE booking.wait_requests SET left_at=now(),version=version+1 WHERE studio_id=$1 AND guest_id=$2 AND left_at IS NULL", a.StudioID, a.GuestID); err != nil {
		return nil, err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE booking.offers o SET status='stale' FROM booking.wait_requests r
 WHERE r.id=o.request_id AND r.studio_id=$1 AND r.guest_id=$2 AND o.status='open'`, a.StudioID, a.GuestID); err != nil {
		return nil, err
	}
	return map[string]bool{"ok": true}, i.matchStudio(ctx, tx, a.StudioID)
}
