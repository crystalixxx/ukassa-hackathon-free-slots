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

// Run retries unacknowledged events. The receiver deduplicates on event_id.
func (w Outbox) Run(ctx context.Context) {
	for ctx.Err() == nil {
		found, err := w.deliver(ctx)
		if err != nil && ctx.Err() == nil {
			log.Printf("outbox: %v", err)
		}
		if found && err == nil {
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
	err := w.DB.QueryRowContext(ctx, "SELECT event_id,event FROM booking.outbox WHERE delivered_at IS NULL ORDER BY seq LIMIT 1").Scan(&id, &body)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, w.Endpoint, bytes.NewReader(body))
	if err != nil {
		return true, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+w.Token)
	res, err := w.Client.Do(req)
	if err != nil {
		return true, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return true, fmt.Errorf("event %s: %s", id, res.Status)
	}
	var ack struct {
		OK bool `json:"ok"`
	}
	if err := json.NewDecoder(res.Body).Decode(&ack); err != nil || !ack.OK {
		return true, fmt.Errorf("event %s: missing inbox acknowledgement", id)
	}
	_, err = w.DB.ExecContext(ctx, "UPDATE booking.outbox SET delivered_at=now() WHERE event_id=$1 AND delivered_at IS NULL", id)
	return true, err
}
