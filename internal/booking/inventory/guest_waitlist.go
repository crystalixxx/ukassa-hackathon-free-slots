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

type OfferState struct {
	ServiceID string `json:"service_id"`
	OfferID   string `json:"offer_id"`
	RequestID string `json:"request_id"`
	Status    string `json:"status"`
	BookingID string `json:"booking_id,omitempty"`
}

type guestWaitlist struct {
	Threads  []RequestThread `json:"threads"`
	CanLeave bool            `json:"can_leave"`
	Services []Service       `json:"services"`
	Requests []WaitRequest   `json:"requests"`
	Offers   []OfferState    `json:"offer_states"`
	Timezone string          `json:"timezone"`
}

func (i Inventory) registerGuestWaitlist(mux *http.ServeMux, c *js.Compiler) {
	for _, path := range []string{"/guest", "/internal"} {
		registerInput(mux, i, c, "POST "+path+"/request-threads", true, i.startThread)
	}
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
	result = guestWaitlist{CanLeave: len(data.Requests) > 0, Requests: data.Requests, Services: data.Services, Timezone: data.Timezone, Offers: []OfferState{}}
	result.Threads, err = requestThreads(ctx, tx, a)
	if err == nil {
		result.Offers, err = i.offerStates(ctx, tx, a, data.AcceptsDeposits)
	}
	if err != nil {
		return result, err
	}
	for _, o := range result.Offers {
		if o.Status == "held" {
			result.CanLeave = true
		}
	}
	return result, tx.Commit()
}
func (i Inventory) offerStates(ctx context.Context, tx *sql.Tx, a platform.Actor, deposits bool) ([]OfferState, error) {
	list := []OfferState{}
	rows, err := tx.QueryContext(ctx, `SELECT o.service_id,o.id,o.request_id,COALESCE(o.booking_id,''),
  CASE WHEN r.left_at IS NOT NULL AND o.status IN ('stale','open') THEN 'left'
       WHEN o.status IN ('open','stale') AND o.deposit_minor>0 AND NOT $3 THEN 'payment_unavailable'
       WHEN o.status='open' AND o.valid_until<=statement_timestamp() THEN 'expired'
       WHEN o.status='open' AND `+changedTerms+` THEN 'stale'
       ELSE o.status END
 FROM booking.offers o JOIN booking.wait_requests r ON r.id=o.request_id JOIN booking.sessions s ON s.id=o.session_id
 WHERE r.studio_id=$1 AND r.guest_id=$2 ORDER BY r.queue_position,o.id`, a.StudioID, a.GuestID, deposits)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var o OfferState
		if err := rows.Scan(&o.ServiceID, &o.OfferID, &o.RequestID, &o.BookingID, &o.Status); err != nil {
			return nil, err
		}
		list = append(list, o)
	}
	return list, rows.Err()
}

// The self-service form edits an existing request. Reopening it in another tab
// while an earlier creation is still in flight cannot add a second queue entry.
func (i Inventory) createGuestRequest(ctx context.Context, tx *sql.Tx, a platform.Actor, id string, input changeRequest) (any, error) {
	if input.ThreadID == "" {
		if err := checkEditableActivity(ctx, tx, a, input.Preferences.ServiceID); err != nil {
			return nil, err
		}
	}
	return i.saveRequest(ctx, tx, a, id, input)
}

type leaveCommand struct {
	RequestID string `json:"request_id,omitempty"`
	CommandID string `json:"command_id"`
}

func (i Inventory) leaveWaitlist(ctx context.Context, tx *sql.Tx, a platform.Actor, _ string, in leaveCommand) (any, error) {
	// Mark all current requests, including held ones, so expiring a reserve
	// cannot re-enrol a guest who has left. Existing bookings keep their status.
	if _, err := tx.ExecContext(ctx, "UPDATE booking.wait_requests SET left_at=now(),version=version+1 WHERE studio_id=$1 AND guest_id=$2 AND left_at IS NULL AND ($3='' OR id=$3)", a.StudioID, a.GuestID, in.RequestID); err != nil {
		return nil, err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE booking.offers o SET status='stale' FROM booking.wait_requests r
 WHERE r.id=o.request_id AND r.studio_id=$1 AND r.guest_id=$2 AND o.status='open' AND ($3='' OR r.id=$3)`, a.StudioID, a.GuestID, in.RequestID); err != nil {
		return nil, err
	}
	if _, err := tx.ExecContext(ctx, "UPDATE booking.request_drafts SET closed=true WHERE studio_id=$1 AND guest_id=$2 AND ($3='' OR id=$3)", a.StudioID, a.GuestID, in.RequestID); err != nil {
		return nil, err
	}
	return map[string]bool{"ok": true}, i.matchStudio(ctx, tx, a.StudioID)
}
