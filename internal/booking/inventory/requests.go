package inventory

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"

	"freeslot.local/app/internal/platform"
)

type Window struct {
	LocalDate     string `json:"local_date,omitempty"`
	Weekdays      []int  `json:"weekdays"`
	EarliestLocal string `json:"earliest_local"`
}
type Preferences struct {
	ServiceID        string   `json:"service_id"`
	GroupSize        int      `json:"group_size"`
	BudgetTotalMinor int64    `json:"budget_total_minor"`
	Windows          []Window `json:"windows"`
}
type WaitRequest struct {
	RequestID   string      `json:"request_id"`
	Version     int         `json:"version"`
	Preferences Preferences `json:"preferences"`
}
type changeRequest struct {
	CommandID       string      `json:"command_id"`
	ExpectedVersion int         `json:"expected_version"`
	Preferences     Preferences `json:"preferences"`
	DeclineOfferID  string      `json:"decline_offer_id"`
}
type guestContext struct {
	AcceptsDeposits bool          `json:"accepts_deposits"`
	Services        []Service     `json:"services"`
	Timezone        string        `json:"timezone"`
	Requests        []WaitRequest `json:"requests"`
	Offers          []Quote       `json:"offers"`
}

var errInvalid = errors.New("invalid request")

func (i Inventory) contextForGuest(ctx context.Context, tx *sql.Tx, a platform.Actor) (guestContext, error) {
	out, err := i.guestPreferences(ctx, tx, a)
	if err == nil {
		out.Offers, err = i.openOffers(ctx, tx, a)
	}
	return out, err
}

func (i Inventory) guestPreferences(ctx context.Context, tx *sql.Tx, a platform.Actor) (guestContext, error) {
	out := guestContext{AcceptsDeposits: i.acceptsDeposits(a.StudioID), Services: []Service{}, Requests: []WaitRequest{}, Offers: []Quote{}}
	err := tx.QueryRowContext(ctx, "SELECT timezone FROM booking.inventory_studios WHERE id=$1", a.StudioID).Scan(&out.Timezone)
	if err != nil {
		return out, err
	}
	services, err := tx.QueryContext(ctx, "SELECT id,COALESCE(display_name,id) FROM booking.services WHERE studio_id=$1 ORDER BY id", a.StudioID)
	if err != nil {
		return out, err
	}
	defer services.Close()
	for services.Next() {
		var service Service
		if err := services.Scan(&service.ServiceID, &service.Name); err != nil {
			return out, err
		}
		out.Services = append(out.Services, service)
	}
	if err := services.Err(); err != nil {
		return out, err
	}
	rows, err := tx.QueryContext(ctx, `SELECT r.id,r.version,r.preferences FROM booking.wait_requests r
 WHERE r.studio_id=$1 AND r.guest_id=$2 AND r.left_at IS NULL AND NOT EXISTS
 (SELECT FROM booking.offers o WHERE o.request_id=r.id AND o.status IN ('held','confirmed')) ORDER BY r.queue_position`, a.StudioID, a.GuestID)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	for rows.Next() {
		var req WaitRequest
		var raw []byte
		if err := rows.Scan(&req.RequestID, &req.Version, &raw); err != nil {
			return out, err
		}
		if err := json.Unmarshal(raw, &req.Preferences); err != nil {
			return out, err
		}
		out.Requests = append(out.Requests, req)
	}
	if err := rows.Err(); err != nil {
		return out, err
	}
	return out, nil
}

func (i Inventory) openOffers(ctx context.Context, db interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}, a platform.Actor) ([]Quote, error) {
	offers, err := db.QueryContext(ctx, `SELECT `+offerColumns+` FROM booking.offers o JOIN booking.wait_requests r ON r.id=o.request_id
 JOIN booking.sessions s ON s.id=o.session_id
 WHERE r.studio_id=$1 AND r.guest_id=$2 AND o.status='open' AND o.valid_until>statement_timestamp()
 AND (o.deposit_minor=0 OR $3) AND NOT `+changedTerms+` ORDER BY r.queue_position`, a.StudioID, a.GuestID, i.acceptsDeposits(a.StudioID))
	if err != nil {
		return nil, err
	}
	defer offers.Close()
	list := []Quote{}
	for offers.Next() {
		q, err := scanOffer(offers)
		if err != nil {
			return nil, err
		}
		list = append(list, q)
	}
	return list, offers.Err()
}

func (i Inventory) saveRequest(ctx context.Context, tx *sql.Tx, a platform.Actor, id string, input changeRequest) (any, error) {
	p := input.Preferences
	var known bool
	err := tx.QueryRowContext(ctx, "SELECT EXISTS (SELECT FROM booking.services WHERE studio_id=$1 AND id=$2)", a.StudioID, p.ServiceID).Scan(&known)
	if err != nil {
		return nil, err
	}
	if !known || p.GroupSize > 1<<31-1 {
		return nil, errInvalid
	}
	raw, err := json.Marshal(p)
	if err != nil {
		return nil, err
	}
	result := WaitRequest{RequestID: id, Preferences: p}
	if id == "" {
		result.RequestID = rand.Text()
		err = tx.QueryRowContext(ctx, `INSERT INTO booking.wait_requests(id,studio_id,guest_id,preferences)
 VALUES($1,$2,$3,$4) RETURNING version`, result.RequestID, a.StudioID, a.GuestID, string(raw)).Scan(&result.Version)
	} else {
		var current int
		err = tx.QueryRowContext(ctx, `SELECT version FROM booking.wait_requests r WHERE id=$1 AND studio_id=$2 AND guest_id=$3 AND left_at IS NULL
 AND NOT EXISTS (SELECT FROM booking.offers o WHERE o.request_id=r.id AND o.status IN ('held','confirmed'))`, id, a.StudioID, a.GuestID).Scan(&current)
		if err != nil {
			return nil, err
		}
		if current != input.ExpectedVersion {
			return nil, ErrStaleVersion
		}
		if input.DeclineOfferID != "" {
			o, err := i.activeOffer(ctx, tx, a, input.DeclineOfferID, 0)
			if err != nil {
				return nil, err
			}
			if o.request != id {
				return nil, ErrOfferNotFound
			}
			if err := closeOffer(ctx, tx, o.OfferID, "declined"); err != nil {
				return nil, err
			}
		}
		// Invalidate only the open quote for this request. A stale quote lets
		// matchStudio offer the same session again with the revised group size.
		_, err = tx.ExecContext(ctx, `UPDATE booking.offers o SET status='stale'
 FROM booking.wait_requests r JOIN booking.inventory_studios st ON st.id=r.studio_id
 CROSS JOIN (SELECT $2::jsonb AS prefs) patch
 WHERE r.id=$1 AND o.request_id=r.id AND r.preferences<>patch.prefs
 AND o.status='open' AND o.valid_until>statement_timestamp()
 AND (o.service_id<>patch.prefs->>'service_id'
      OR o.seats<>(patch.prefs->>'group_size')::int
      OR o.total_minor>(patch.prefs->>'budget_total_minor')::bigint
      OR NOT booking.in_window(patch.prefs->'windows',o.starts_at AT TIME ZONE st.timezone))`, id, string(raw))
		if err != nil {
			return nil, err
		}
		err = tx.QueryRowContext(ctx, `UPDATE booking.wait_requests SET version=version+1,preferences=$2 WHERE id=$1 RETURNING version`, id, string(raw)).Scan(&result.Version)
	}
	if err != nil {
		return nil, err
	}
	return result, i.matchStudio(ctx, tx, a.StudioID)
}
