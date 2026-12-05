package worker

import (
	"database/sql"
	"errors"
	"os"
	"strings"
	"testing"

	_ "github.com/lib/pq"
)

// Use the production claim and retry queries against a private copy so this
// test cannot consume the events of a running worker or another test.
func TestOutboxRetryPreservesGuestOrderAndLetsOtherGuestsProceed(t *testing.T) {
	dsn := os.Getenv("BOOKING_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("set BOOKING_TEST_DATABASE_URL to run against PostgreSQL")
	}
	db, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	tx, err := db.BeginTx(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := tx.Exec(q, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec("CREATE TEMP TABLE delivery_test (LIKE booking.outbox INCLUDING ALL) ON COMMIT DROP")
	exec(`INSERT INTO delivery_test(event_id,event) VALUES
		('first','{"studio_id":"A","guest_id":"one"}'),
		('second','{"studio_id":"A","guest_id":"one"}'),
		('neighbor','{"studio_id":"A","guest_id":"two"}'),
		('other','{"studio_id":"B","guest_id":"one"}')`)
	claim := func(want string, attempt int) {
		t.Helper()
		var id, body string
		var n int
		err := tx.QueryRow(strings.ReplaceAll(claimEvent, "booking.outbox", "pg_temp.delivery_test")).Scan(&id, &body, &n)
		if want == "" && errors.Is(err, sql.ErrNoRows) {
			return
		}
		if err != nil || id != want || n != attempt {
			t.Fatalf("claim = (%q, %d, %v), want (%q, %d)", id, n, err, want, attempt)
		}
	}
	claim("first", 1)
	exec(strings.ReplaceAll(retryEvent, "booking.outbox", "pg_temp.delivery_test"), "first", 1)
	claim("neighbor", 1)
	claim("other", 1)
	claim("", 0)
	exec("UPDATE delivery_test SET next_attempt_at=now() WHERE event_id='first'")
	claim("first", 2)
	exec("UPDATE delivery_test SET delivered_at=now() WHERE event_id='first'")
	claim("second", 1)
}
