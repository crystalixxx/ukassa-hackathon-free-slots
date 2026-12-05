package migrations

import (
	"context"
	"database/sql"
	"embed"
	"fmt"
	"io/fs"
	"path"
)

//go:embed inventory/*.sql checkout/*.sql agent/*.sql
var Files embed.FS

// Apply uses a separate ledger per schema and one transaction per migration.
// schema is selected by the caller from the two fixed names below.
func Apply(ctx context.Context, db *sql.DB, schema, module string, files fs.FS) error {
	if schema != "booking" && schema != "agent" {
		return fmt.Errorf("unknown schema %q", schema)
	}
	names, err := fs.Glob(files, path.Join(module, "*.sql"))
	if err != nil {
		return err
	}
	if len(names) == 0 {
		return fmt.Errorf("no migrations for %s", module)
	}
	for _, name := range names {
		body, err := fs.ReadFile(files, name)
		if err != nil {
			return err
		}
		if err := applyOne(ctx, db, schema, name, string(body)); err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
	}
	return nil
}
func applyOne(ctx context.Context, db *sql.DB, schema, name, body string) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, "SELECT pg_advisory_xact_lock(hashtext($1))", "freeslot-migrate-"+schema); err != nil {
		return err
	}
	ledger := schema + ".schema_migrations"
	if _, err = tx.ExecContext(ctx, "CREATE TABLE IF NOT EXISTS "+ledger+" (name text PRIMARY KEY, applied_at timestamptz NOT NULL DEFAULT now())"); err != nil {
		return err
	}
	res, err := tx.ExecContext(ctx, "INSERT INTO "+ledger+" (name) VALUES ($1) ON CONFLICT DO NOTHING", name)
	if err != nil {
		return err
	}
	count, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if count > 0 {
		if _, err = tx.ExecContext(ctx, body); err != nil {
			return err
		}
	}
	return tx.Commit()
}
