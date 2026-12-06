package migrations

import (
	"context"
	"database/sql"
)

// BackfillWaitRequestContacts uses each service's own connection so neither
// runtime role needs read access to the other service's tables.
func BackfillWaitRequestContacts(ctx context.Context, booking, agent *sql.DB) error {
	tx, err := booking.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	marker, err := tx.ExecContext(ctx, `INSERT INTO booking.schema_migrations(name)
 VALUES ('inventory/backfill_wait_request_contacts') ON CONFLICT DO NOTHING`)
	if err != nil {
		return err
	}
	if n, err := marker.RowsAffected(); err != nil || n == 0 {
		return err
	}
	rows, err := agent.QueryContext(ctx, `SELECT studio_id,guest_id,
 COALESCE(NULLIF(thread_id,''),body->>'request_id'),body->>'guest_name',body->>'guest_phone'
 FROM agent.turn_state
 WHERE (body ? 'guest_name' OR body ? 'guest_phone')
 AND (thread_id<>'' OR body->>'request_id'<>'')
 AND (thread_id='' OR COALESCE(body->>'request_id',thread_id)=thread_id)
 ORDER BY (thread_id<>'') DESC`)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var studio, guest, request string
		var name, phone sql.NullString
		if err := rows.Scan(&studio, &guest, &request, &name, &phone); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE booking.wait_requests
 SET guest_name=COALESCE(guest_name,NULLIF($4,'')), guest_phone=COALESCE(guest_phone,NULLIF($5,''))
 WHERE studio_id=$1 AND guest_id=$2 AND id=$3 AND (guest_name IS NULL OR guest_phone IS NULL)`,
			studio, guest, request, name, phone); err != nil {
			return err
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	return tx.Commit()
}
