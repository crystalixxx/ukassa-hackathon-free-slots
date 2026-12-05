package inventory

import (
	"context"
	"database/sql"
	"errors"
	"time"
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
	rows, err := i.DB.QueryContext(ctx, `SELECT s.id,s.starts_at,a.free,b.id,b.seats
 FROM booking.sessions s JOIN booking.inventory_availability a ON a.id=s.id
 LEFT JOIN booking.original_bookings b ON b.session_id=s.id AND NOT b.canceled
 WHERE s.studio_id=$1 ORDER BY s.starts_at,s.id,b.id`, studio)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	sessions := []Session{}
	for rows.Next() {
		var s Session
		var booking sql.NullString
		var seats sql.NullInt64
		if err := rows.Scan(&s.ID, &s.StartsAt, &s.Free, &booking, &seats); err != nil {
			return nil, err
		}
		if len(sessions) == 0 || sessions[len(sessions)-1].ID != s.ID {
			s.Bookings = []Original{}
			sessions = append(sessions, s)
		}
		if booking.Valid {
			last := &sessions[len(sessions)-1]
			last.Bookings = append(last.Bookings, Original{booking.String, int(seats.Int64)})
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
		return matchStudio(ctx, tx, studio)
	})
}
