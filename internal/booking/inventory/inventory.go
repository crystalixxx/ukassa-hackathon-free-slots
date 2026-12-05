package inventory

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"time"

	"freeslot.local/app/internal/platform"
)

type Inventory struct{ DB *sql.DB }
type Original struct {
	BookingID string `json:"booking_id"`
	Seats     int    `json:"seats"`
}
type Session struct {
	ID       string     `json:"session_id"`
	StartsAt time.Time  `json:"starts_at"`
	Free     int        `json:"free_seats"`
	Bookings []Original `json:"bookings"`
}

func (i Inventory) Schedule(ctx context.Context, studio string) ([]Session, error) {
	rows, err := i.DB.QueryContext(ctx, `SELECT s.id,s.starts_at,s.capacity,b.id,b.seats
 FROM booking.sessions s LEFT JOIN booking.original_bookings b ON b.session_id=s.id AND NOT b.canceled
 WHERE s.studio_id=$1 ORDER BY s.starts_at,s.id,b.id`, studio)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	sessions := []Session{}
	for rows.Next() {
		var id string
		var starts time.Time
		var capacity int
		var booking sql.NullString
		var seats sql.NullInt64
		if err := rows.Scan(&id, &starts, &capacity, &booking, &seats); err != nil {
			return nil, err
		}
		if len(sessions) == 0 || sessions[len(sessions)-1].ID != id {
			sessions = append(sessions, Session{id, starts, capacity, []Original{}})
		}
		s := &sessions[len(sessions)-1]
		if booking.Valid {
			s.Bookings = append(s.Bookings, Original{booking.String, int(seats.Int64)})
			s.Free -= int(seats.Int64)
		}
	}
	return sessions, rows.Err()
}

var ErrCommandConflict = errors.New("command already used for a different booking")

func (i Inventory) Cancel(ctx context.Context, studio, booking, command string) error {
	tx, err := i.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var id string
	err = tx.QueryRowContext(ctx, `SELECT b.id FROM booking.original_bookings b JOIN booking.sessions s ON s.id=b.session_id
 WHERE b.id=$1 AND s.studio_id=$2 FOR UPDATE OF b`, booking, studio).Scan(&id)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, "INSERT INTO booking.cancel_commands VALUES ($1,$2,$3) ON CONFLICT DO NOTHING", studio, command, booking)
	if err != nil {
		return err
	}
	var recorded string
	err = tx.QueryRowContext(ctx, "SELECT booking_id FROM booking.cancel_commands WHERE studio_id=$1 AND command_id=$2", studio, command).Scan(&recorded)
	if err != nil {
		return err
	}
	if recorded != booking {
		return ErrCommandConflict
	}
	_, err = tx.ExecContext(ctx, "UPDATE booking.original_bookings SET canceled=true WHERE id=$1", booking)
	if err != nil {
		return err
	}
	return tx.Commit()
}
func (i Inventory) Register(mux *http.ServeMux) {
	for _, route := range []string{"GET /internal/guest-context", "POST /internal/wait-requests", "PATCH /internal/wait-requests/{id}", "POST /internal/tools/search_alternatives", "POST /internal/tools/switch_offer"} {
		mux.HandleFunc(route, platform.Authorized(platform.ServiceToken(), platform.Pending))
	}
	mux.HandleFunc("POST /guest/offers/{id}/decline", platform.Authorized(platform.GuestToken, platform.Pending))
}
