package checkoutmigration

import (
	"context"
	"database/sql"
	_ "embed"
)

//go:embed 001_checkout.sql
var initialSQL string

// Apply is used by the demo. In the shared application this SQL belongs to the Checkout migration sequence.
func Apply(ctx context.Context, db *sql.DB) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	if _, err := tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(915728201)`); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `
		CREATE SCHEMA IF NOT EXISTS booking;
		CREATE TABLE IF NOT EXISTS booking.checkout_migrations (version integer PRIMARY KEY)`); err != nil {
		return err
	}

	var applied bool
	if err := tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM booking.checkout_migrations WHERE version=1)`).Scan(&applied); err != nil {
		return err
	}
	if !applied {
		if _, err := tx.ExecContext(ctx, initialSQL); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO booking.checkout_migrations (version) VALUES (1)`); err != nil {
			return err
		}
	}
	return tx.Commit()
}
