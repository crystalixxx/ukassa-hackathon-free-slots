package worker

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"time"
)

type Outbox struct {
	DB              *sql.DB
	Client          *http.Client
	Endpoint, Token string
}

// A lease lets another worker recover a delivery after a crash. Only a guest's
// earliest undelivered event can be claimed, even when it is waiting for retry.
const claimEvent = `WITH candidate AS (
    SELECT o.seq FROM booking.outbox o
    WHERE o.delivered_at IS NULL AND o.next_attempt_at <= now()
      AND NOT EXISTS (SELECT FROM booking.outbox prev
          WHERE prev.delivered_at IS NULL AND prev.seq < o.seq
            AND prev.event->>'studio_id' = o.event->>'studio_id'
            AND prev.event->>'guest_id' = o.event->>'guest_id')
    ORDER BY o.seq LIMIT 1 FOR UPDATE OF o SKIP LOCKED
)
UPDATE booking.outbox o
SET delivery_attempts=o.delivery_attempts+1, next_attempt_at=now()+interval '30 seconds'
FROM candidate WHERE o.seq=candidate.seq
RETURNING o.event_id,o.event,o.delivery_attempts`

const retryEvent = `UPDATE booking.outbox
 SET next_attempt_at=now()+interval '1 second' * LEAST(delivery_attempts,30)
 WHERE event_id=$1 AND delivery_attempts=$2 AND delivered_at IS NULL`

func (w Outbox) Run(ctx context.Context) {
	for ctx.Err() == nil {
		found, err := w.deliver(ctx)
		if err != nil && ctx.Err() == nil {
			log.Printf("outbox: %v", err)
		}
		if found {
			continue
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(time.Second):
		}
	}
}

func (w Outbox) deliver(ctx context.Context) (bool, error) {
	var id string
	var body []byte
	var attempt int64
	err := w.DB.QueryRowContext(ctx, claimEvent).Scan(&id, &body, &attempt)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if err := w.send(ctx, body); err != nil {
		_, retryErr := w.DB.ExecContext(ctx, retryEvent, id, attempt)
		return true, fmt.Errorf("event %s: %w", id, errors.Join(err, retryErr))
	}
	// The receiver deduplicates on event_id. A stale delivery can safely
	// acknowledge the same immutable event after its lease expired.
	_, err = w.DB.ExecContext(ctx, "UPDATE booking.outbox SET delivered_at=now() WHERE event_id=$1 AND delivered_at IS NULL", id)
	return true, err
}

func (w Outbox) send(ctx context.Context, body []byte) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, w.Endpoint, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+w.Token)
	res, err := w.Client.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("HTTP %s", res.Status)
	}
	var ack struct {
		OK bool `json:"ok"`
	}
	if err := json.NewDecoder(res.Body).Decode(&ack); err != nil || !ack.OK {
		return errors.New("missing inbox acknowledgement")
	}
	return nil
}
