package inventory

import (
	"context"
	"crypto/rand"
	"database/sql"
	"errors"
	"strings"

	"freeslot.local/app/internal/platform"
	"github.com/lib/pq"
)

var errQuota = errors.New("insufficient seats for studio operation")

type quotaInput struct {
	Action            string `json:"action"`
	Seats             int    `json:"seats"`
	GuestName         string `json:"guest_name"`
	ExpectedFreeSeats *int   `json:"expected_free_seats,omitempty"`
}

func (i Inventory) changeQuota(ctx context.Context, tx *sql.Tx, a platform.Actor, id string, input quotaInput) (any, error) {
	var free, publishable int
	err := tx.QueryRowContext(ctx, `SELECT v.free,v.publishable FROM booking.sessions s
 JOIN booking.inventory_availability v ON v.id=s.id WHERE s.id=$1 AND s.studio_id=$2
 AND s.starts_at>statement_timestamp() AND s.service_id IS NOT NULL FOR UPDATE OF s`, id, a.StudioID).Scan(&free, &publishable)
	if err != nil {
		return nil, err
	}
	// The studio transaction lock serializes quota changes and guest holds.
	if input.ExpectedFreeSeats != nil && *input.ExpectedFreeSeats != free {
		return nil, errQuota
	}
	result := map[string]any{"ok": true}
	switch input.Action {
	case "publish":
		if input.Seats > publishable {
			return nil, errQuota
		}
		_, err = tx.ExecContext(ctx, "UPDATE booking.sessions SET published_seats=published_seats+$2 WHERE id=$1", id, input.Seats)
	case "withdraw":
		if input.Seats > free {
			return nil, errQuota
		}
		_, err = tx.ExecContext(ctx, "UPDATE booking.sessions SET published_seats=published_seats-$2 WHERE id=$1", id, input.Seats)
	case "book":
		name := strings.TrimSpace(input.GuestName)
		if name == "" {
			return nil, inputError("Укажите имя гостя для записи.")
		}
		if input.Seats > free {
			return nil, errQuota
		}
		bookingID := "manual-" + rand.Text()
		_, err = tx.ExecContext(ctx, `INSERT INTO booking.original_bookings(id,session_id,seats,manual_guest_name) VALUES($1,$2,$3,$4)`, bookingID, id, input.Seats, name)
		result["booking_id"] = bookingID
	default:
		return nil, errInvalid
	}
	if err != nil {
		return nil, err
	}
	if input.Action != "publish" {
		if err := reconcileOpenSeats(ctx, tx, id, free-input.Seats); err != nil {
			return nil, err
		}
	}
	return result, i.matchStudio(ctx, tx, a.StudioID)
}

// Keep the earliest outstanding quotes that still fit. Other requests stay
// in the queue and can receive a new offer after places become available.
func reconcileOpenSeats(ctx context.Context, tx *sql.Tx, session string, remaining int) error {
	rows, err := tx.QueryContext(ctx, `SELECT o.id,o.seats FROM booking.offers o JOIN booking.wait_requests r ON r.id=o.request_id
 WHERE o.session_id=$1 AND o.status='open' AND o.valid_until>statement_timestamp() ORDER BY r.queue_position`, session)
	if err != nil {
		return err
	}
	defer rows.Close()
	var stale []string
	for rows.Next() {
		var id string
		var seats int
		if err := rows.Scan(&id, &seats); err != nil {
			return err
		}
		if seats <= remaining {
			remaining -= seats
		} else {
			stale = append(stale, id)
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	if len(stale) == 0 {
		return nil
	}
	_, err = tx.ExecContext(ctx, "UPDATE booking.offers SET status='stale' WHERE id=ANY($1)", pq.Array(stale))
	return err
}
