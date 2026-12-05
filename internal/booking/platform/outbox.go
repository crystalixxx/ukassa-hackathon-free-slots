// Package platform contains infrastructure shared within Booking.
package platform

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"

	"freeslot.local/app/internal/events"
)

// Append records an event in the same transaction as the business change.
func Append(ctx context.Context, tx *sql.Tx, event events.Event) error {
	body, err := json.Marshal(event)
	if err != nil {
		return err
	}
	var same bool
	err = tx.QueryRowContext(ctx, `INSERT INTO booking.outbox AS o (event_id,event) VALUES ($1,$2)
 ON CONFLICT(event_id) DO UPDATE SET event_id=o.event_id RETURNING event=$2::jsonb`, event.EventID, string(body)).Scan(&same)
	if err != nil {
		return err
	}
	if !same {
		return fmt.Errorf("event %q already has another payload", event.EventID)
	}
	return nil
}
