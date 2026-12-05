package platform

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"net/http"
	"strings"
)

// Actor is derived from a verified guest session or delegated service context.
type Actor struct {
	StudioID string `json:"studio_id"`
	GuestID  string `json:"guest_id,omitempty"`
}

const (
	StudioRole = "studio"
	GuestRole  = "guest"
)

type ActorHandler func(http.ResponseWriter, *http.Request, Actor)
type SessionLookup func(context.Context, string) (Actor, error)

var ErrForbidden = errors.New("invalid session")

// Booking owns the session store. Agent resolves guest sessions over HTTP.
func DatabaseSessions(db *sql.DB, role string) SessionLookup {
	return func(ctx context.Context, token string) (Actor, error) {
		var a Actor
		hash := sha256.Sum256([]byte(token))
		err := db.QueryRowContext(ctx, `SELECT studio_id,COALESCE(guest_id,'') FROM booking.access_sessions
 WHERE token_hash=$1 AND role=$2`, hash[:], role).Scan(&a.StudioID, &a.GuestID)
		if errors.Is(err, sql.ErrNoRows) {
			err = ErrForbidden
		}
		return a, err
	}
}

func WithSession(role string, lookup SessionLookup, next ActorHandler) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		token, bearer := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		if bearer && ((role == GuestRole && token == GuestToken) || (role == StudioRole && token == StudioToken)) {
			actor := DemoActor
			if role == StudioRole {
				actor.GuestID = ""
			}
			next(w, r, actor)
			return
		}
		if bearer && len(token) == 64 {
			if _, err := hex.DecodeString(token); err == nil {
				a, err := lookup(r.Context(), token)
				if err == nil {
					next(w, r, a)
					return
				}
				if !errors.Is(err, ErrForbidden) {
					Error(w, 503, "unavailable", "Не удалось проверить сессию.")
					return
				}
			}
		}
		Error(w, 403, "forbidden", "Для маршрута нужна соответствующая сессия.")
	}
}
