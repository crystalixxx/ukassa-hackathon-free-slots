package inventory

import (
	"context"
	"crypto/rand"
	"database/sql"
	"errors"

	"freeslot.local/app/internal/platform"
)

type RequestThread struct {
	RequestID string `json:"request_id"`
	ServiceID string `json:"service_id"`
	Status    string `json:"status"`
}

type StartThread struct {
	CommandID string `json:"command_id"`
	ServiceID string `json:"service_id,omitempty"`
	DraftID   string `json:"draft_id,omitempty"`
	Replaces  string `json:"replaces,omitempty"`
}

func (i Inventory) startThread(ctx context.Context, tx *sql.Tx, a platform.Actor, _ string, in StartThread) (any, error) {
	if in.ServiceID == "" {
		if in.Replaces != "" || in.DraftID != "" {
			return nil, errInvalid
		}
		t := RequestThread{RequestID: rand.Text(), Status: "draft"}
		_, err := tx.ExecContext(ctx, "INSERT INTO booking.request_drafts(id,studio_id,guest_id) VALUES($1,$2,$3)", t.RequestID, a.StudioID, a.GuestID)
		return t, err
	}
	var exists bool
	if err := tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT FROM booking.services WHERE studio_id=$1 AND id=$2)", a.StudioID, in.ServiceID).Scan(&exists); err != nil {
		return nil, err
	}
	if !exists {
		return nil, errInvalid
	}
	if in.DraftID != "" {
		if in.Replaces != "" {
			return nil, errInvalid
		}
		threads, err := requestThreads(ctx, tx, a)
		if err != nil {
			return nil, err
		}
		var source, existing RequestThread
		for _, t := range threads {
			if t.RequestID == in.DraftID {
				source = t
			} else if t.ServiceID == in.ServiceID && (t.Status == "waiting" || t.Status == "draft") {
				existing = t
			}
		}
		if source.Status != "draft" || (source.ServiceID != "" && source.ServiceID != in.ServiceID) {
			return nil, ErrStaleVersion
		}
		if existing.RequestID != "" {
			return existing, nil
		}
		_, err = tx.ExecContext(ctx, "UPDATE booking.request_drafts SET service_id=$2 WHERE id=$1", source.RequestID, in.ServiceID)
		source.ServiceID = in.ServiceID
		return source, err
	}
	if in.Replaces != "" {
		if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT FROM booking.wait_requests r WHERE studio_id=$1 AND guest_id=$2 AND id=$3 AND left_at IS NULL AND preferences->>'service_id'<>$4 AND NOT EXISTS(SELECT FROM booking.offers o WHERE o.request_id=r.id AND o.status IN ('held','confirmed'))
 UNION ALL SELECT FROM booking.request_drafts WHERE studio_id=$1 AND guest_id=$2 AND id=$3 AND service_id<>$4 AND NOT closed)`, a.StudioID, a.GuestID, in.Replaces, in.ServiceID).Scan(&exists); err != nil {
			return nil, err
		}
		if !exists {
			return nil, ErrStaleVersion
		}
	}
	// Opening the same activity in a second tab resumes its existing draft.
	var existing RequestThread
	err := tx.QueryRowContext(ctx, `SELECT id,service_id,'draft' FROM booking.request_drafts WHERE studio_id=$1 AND guest_id=$2 AND service_id=$3 AND NOT closed AND COALESCE(replaces,'')=$4 ORDER BY created_at LIMIT 1`, a.StudioID, a.GuestID, in.ServiceID, in.Replaces).Scan(&existing.RequestID, &existing.ServiceID, &existing.Status)
	if err == nil {
		return existing, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}
	if err := checkEditableActivity(ctx, tx, a, in.ServiceID); err != nil {
		return nil, err
	}
	t := RequestThread{RequestID: rand.Text(), ServiceID: in.ServiceID, Status: "draft"}
	_, err = tx.ExecContext(ctx, "INSERT INTO booking.request_drafts(id,studio_id,guest_id,service_id,replaces) VALUES($1,$2,$3,$4,NULLIF($5,''))", t.RequestID, a.StudioID, a.GuestID, t.ServiceID, in.Replaces)
	return t, err
}

func checkEditableActivity(ctx context.Context, tx *sql.Tx, a platform.Actor, service string) error {
	var exists bool
	err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT FROM booking.wait_requests r
 WHERE studio_id=$1 AND guest_id=$2 AND left_at IS NULL AND preferences->>'service_id'=$3
 AND NOT EXISTS(SELECT FROM booking.offers o WHERE o.request_id=r.id AND o.status IN ('held','confirmed')))`, a.StudioID, a.GuestID, service).Scan(&exists)
	if err == nil && exists {
		return errAlreadyWaiting
	}
	return err
}

func requestThreads(ctx context.Context, tx *sql.Tx, a platform.Actor) ([]RequestThread, error) {
	rows, err := tx.QueryContext(ctx, `SELECT id, service, status FROM (
 SELECT r.id,r.preferences->>'service_id' AS service, CASE WHEN o.status IN ('held','confirmed') THEN o.status WHEN r.left_at IS NOT NULL THEN 'closed' ELSE 'waiting' END AS status, r.queue_position AS pos, NULL::timestamptz AS created
 FROM booking.wait_requests r LEFT JOIN booking.offers o ON o.request_id=r.id AND o.status IN ('held','confirmed')
 WHERE r.studio_id=$1 AND r.guest_id=$2 UNION ALL
 SELECT d.id,COALESCE(d.service_id,''),CASE WHEN d.closed THEN 'closed' ELSE 'draft' END,NULL,d.created_at FROM booking.request_drafts d WHERE d.studio_id=$1 AND d.guest_id=$2
 ) threads ORDER BY pos DESC NULLS FIRST,created DESC`, a.StudioID, a.GuestID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list := []RequestThread{}
	for rows.Next() {
		var t RequestThread
		if err := rows.Scan(&t.RequestID, &t.ServiceID, &t.Status); err != nil {
			return nil, err
		}
		list = append(list, t)
	}
	return list, rows.Err()
}
