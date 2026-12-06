package inventory

import (
	"context"
	"database/sql"
	"errors"
	"time"
)

type Inventory struct {
	DB *sql.DB
	// AcceptsDeposits reports whether Checkout tracks payments for this studio.
	AcceptsDeposits func(string) bool
}

func (i Inventory) acceptsDeposits(studio string) bool {
	return i.AcceptsDeposits != nil && i.AcceptsDeposits(studio)
}

type Original struct {
	GuestName string `json:"guest_name,omitempty"`
	BookingID string `json:"booking_id"`
	Seats     int    `json:"seats"`
}
type Reservation struct {
	BookingID    string `json:"booking_id"`
	GuestID      string `json:"guest_id"`
	Seats        int    `json:"seats"`
	Status       string `json:"status"`
	TotalMinor   int64  `json:"total_minor"`
	DepositMinor int64  `json:"deposit_minor"`
}
type Session struct {
	Price        int64         `json:"price_per_seat_minor"`
	Deposit      int64         `json:"deposit_per_seat_minor"`
	ServiceName  string        `json:"service_name"`
	Published    int           `json:"published_seats"`
	Publishable  int           `json:"publishable_seats"`
	ID           string        `json:"session_id"`
	StartsAt     time.Time     `json:"starts_at"`
	Free         int           `json:"free_seats"`
	Bookings     []Original    `json:"bookings"`
	Reservations []Reservation `json:"reservations"`
}

func (i Inventory) Schedule(ctx context.Context, studio string) ([]Session, error) {
	rows, err := i.DB.QueryContext(ctx, `SELECT s.id,s.starts_at,COALESCE(svc.display_name,s.service_id,''),COALESCE(s.price_per_seat,0),COALESCE(s.deposit_per_seat,0),s.published_seats,a.publishable,a.free,b.id,b.seats,b.guest_id,b.status,b.manual_guest_name,b.total_minor,b.deposit_minor
 FROM booking.sessions s JOIN booking.inventory_availability a ON a.id=s.id
 LEFT JOIN booking.services svc ON svc.studio_id=s.studio_id AND svc.id=s.service_id
 LEFT JOIN LATERAL (
   SELECT ob.id,ob.seats,NULL::text AS guest_id,NULL::text AS status,ob.manual_guest_name,NULL::bigint AS total_minor,NULL::bigint AS deposit_minor
   FROM booking.original_bookings ob WHERE ob.session_id=s.id AND NOT ob.canceled
   UNION ALL
   SELECT o.booking_id,o.seats,r.guest_id,o.status,NULL::text,o.total_minor,o.deposit_minor
   FROM booking.offers o JOIN booking.wait_requests r ON r.id=o.request_id
   WHERE o.session_id=s.id AND o.status IN ('held','confirmed')
 ) b ON true
 WHERE s.studio_id=$1 ORDER BY s.starts_at,s.id,b.id`, studio)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	sessions := []Session{}
	for rows.Next() {
		var s Session
		var booking, guest, status, name sql.NullString
		var seats, total, deposit sql.NullInt64
		if err := rows.Scan(&s.ID, &s.StartsAt, &s.ServiceName, &s.Price, &s.Deposit, &s.Published, &s.Publishable, &s.Free, &booking, &seats, &guest, &status, &name, &total, &deposit); err != nil {
			return nil, err
		}
		if len(sessions) == 0 || sessions[len(sessions)-1].ID != s.ID {
			s.Bookings = []Original{}
			s.Reservations = []Reservation{}
			sessions = append(sessions, s)
		}
		last := &sessions[len(sessions)-1]
		if status.Valid {
			last.Reservations = append(last.Reservations, Reservation{
				BookingID: booking.String, GuestID: guest.String, Seats: int(seats.Int64), Status: status.String,
				TotalMinor: total.Int64, DepositMinor: deposit.Int64,
			})
		} else if booking.Valid {
			last.Bookings = append(last.Bookings, Original{BookingID: booking.String, Seats: int(seats.Int64), GuestName: name.String})
		}
	}
	return sessions, rows.Err()
}

var ErrCommandConflict = errors.New("command already used for a different operation")

// Serialize queue allocation across sessions of one studio, including switches.
// Checkout calls lockStudio inside the transaction that also writes the order.
func lockStudio(ctx context.Context, tx *sql.Tx, studio string) error {
	_, err := tx.ExecContext(ctx, "SELECT pg_advisory_xact_lock(3,hashtext($1))", studio)
	return err
}

func (i Inventory) transaction(ctx context.Context, studio string, fn func(*sql.Tx) error) error {
	tx, err := i.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := lockStudio(ctx, tx, studio); err != nil {
		return err
	}
	if err := fn(tx); err != nil {
		return err
	}
	return tx.Commit()
}

func (i Inventory) Cancel(ctx context.Context, studio, booking, command string) error {
	return i.transaction(ctx, studio, func(tx *sql.Tx) error {
		var id string
		err := tx.QueryRowContext(ctx, `SELECT b.id FROM booking.original_bookings b JOIN booking.sessions s ON s.id=b.session_id
 WHERE b.id=$1 AND s.studio_id=$2 FOR UPDATE OF s,b`, booking, studio).Scan(&id)
		if err != nil {
			return err
		}
		err = tx.QueryRowContext(ctx, `INSERT INTO booking.cancel_commands AS c VALUES ($1,$2,$3)
 ON CONFLICT (studio_id,command_id) DO UPDATE SET booking_id=c.booking_id RETURNING booking_id`, studio, command, booking).Scan(&id)
		if err != nil {
			return err
		}
		if id != booking {
			return ErrCommandConflict
		}
		res, err := tx.ExecContext(ctx, "UPDATE booking.original_bookings SET canceled=true WHERE id=$1 AND NOT canceled", booking)
		if err != nil {
			return err
		}
		count, err := res.RowsAffected()
		if err != nil || count == 0 {
			return err
		}
		return i.matchStudio(ctx, tx, studio)
	})
}
