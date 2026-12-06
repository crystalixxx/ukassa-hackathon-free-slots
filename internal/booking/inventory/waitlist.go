package inventory

import (
	"context"
	"encoding/json"
)

type studioRequest struct {
	RequestID   string      `json:"request_id"`
	GuestID     string      `json:"guest_id"`
	GuestName   string      `json:"guest_name,omitempty"`
	GuestPhone  string      `json:"guest_phone,omitempty"`
	ServiceName string      `json:"service_name"`
	Preferences Preferences `json:"preferences"`
	Status      string      `json:"status"`
}

func (i Inventory) waitlist(ctx context.Context, studioID string) ([]studioRequest, error) {
	rows, err := i.DB.QueryContext(ctx, `SELECT r.id, r.guest_id, COALESCE(r.guest_name,''), COALESCE(r.guest_phone,''), COALESCE(svc.display_name,svc.id),
 r.preferences, CASE WHEN o.status IN ('held','confirmed') THEN o.status
 WHEN o.status='open' AND (o.deposit_minor=0 OR $2) AND o.valid_until>statement_timestamp() AND NOT `+changedTerms+` THEN 'offered'
 ELSE 'waiting' END
 FROM booking.wait_requests r
 JOIN booking.services svc ON svc.studio_id=r.studio_id AND svc.id=r.preferences->>'service_id'
 LEFT JOIN booking.offers o ON o.request_id=r.id AND o.status IN ('open','held','confirmed')
 LEFT JOIN booking.sessions s ON s.id=o.session_id
 WHERE r.studio_id=$1 AND (r.left_at IS NULL OR o.status IN ('held','confirmed')) ORDER BY r.queue_position`, studioID, i.acceptsDeposits(studioID))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	requests := []studioRequest{}
	for rows.Next() {
		var row studioRequest
		var raw []byte
		if err := rows.Scan(&row.RequestID, &row.GuestID, &row.GuestName, &row.GuestPhone, &row.ServiceName, &raw, &row.Status); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(raw, &row.Preferences); err != nil {
			return nil, err
		}
		requests = append(requests, row)
	}
	return requests, rows.Err()
}
