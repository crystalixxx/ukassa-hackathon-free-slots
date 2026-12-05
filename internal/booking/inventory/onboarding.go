package inventory

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"regexp"
	"strings"
	"time"

	"freeslot.local/app/internal/platform"
	js "github.com/santhosh-tekuri/jsonschema/v6"
)

type inputError string

func (e inputError) Error() string { return string(e) }

type studioSetup struct {
	Name             string `json:"name"`
	Timezone         string `json:"timezone"`
	PaymentProfileID string `json:"payment_profile_id"`
	AdminToken       string `json:"admin_token"`
}
type StudioProfile struct {
	StudioID         string `json:"studio_id"`
	Name             string `json:"name"`
	Timezone         string `json:"timezone"`
	PaymentProfileID string `json:"payment_profile_id"`
	Configured       bool   `json:"configured"`
}
type Service struct {
	ServiceID string `json:"service_id"`
	Name      string `json:"name"`
}
type initialBooking struct {
	Ref   string `json:"ref"`
	Seats int    `json:"seats"`
}
type initialSession struct {
	Ref       string           `json:"ref"`
	ServiceID string           `json:"service_id"`
	StartsAt  time.Time        `json:"starts_at"`
	Capacity  int              `json:"capacity"`
	Price     int64            `json:"price_per_seat_minor"`
	Deposit   int64            `json:"deposit_per_seat_minor"`
	Bookings  []initialBooking `json:"bookings"`
}
type catalog struct {
	Services []Service        `json:"services"`
	Sessions []initialSession `json:"sessions"`
}

var studioSlug = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]{0,63}$`)

func (i Inventory) registerOnboarding(mux *http.ServeMux, c *js.Compiler) {
	const provision = "PUT /internal/studios/{id}"
	schema := schemaFor(c, provision)
	mux.HandleFunc(provision, func(w http.ResponseWriter, r *http.Request) {
		operator := os.Getenv("ONBOARDING_TOKEN")
		if operator == "" || r.Header.Get("Authorization") != "Bearer "+operator {
			platform.Error(w, 403, "forbidden", "Требуется доступ оператора подключения.")
			return
		}
		var in studioSetup
		if _, _, ok := readInput(w, r, schema, &in); !ok {
			return
		}
		id := r.PathValue("id")
		if !studioSlug.MatchString(id) || strings.TrimSpace(in.Name) == "" {
			respond(w, nil, errInvalid)
			return
		}
		var profile StudioProfile
		err := i.transaction(r.Context(), id, func(tx *sql.Tx) error {
			if err := provisionStudio(r.Context(), tx, id, in); err != nil {
				return err
			}
			var err error
			profile, err = readProfile(r.Context(), tx, id)
			return err
		})
		respond(w, profile, err)
	})
	registerInput(mux, i, c, "PUT /studio/onboarding", false, importCatalog)
	registerInput(mux, i, c, "POST /studio/guest-sessions", false, issueGuestSession)
	mux.HandleFunc("GET /studio/onboarding", i.authorized("/studio/onboarding", func(w http.ResponseWriter, r *http.Request, a platform.Actor) {
		p, err := i.Profile(r.Context(), a.StudioID)
		respond(w, p, err)
	}))
	mux.HandleFunc("GET /guest/session", i.authorized("/guest/session", func(w http.ResponseWriter, r *http.Request, a platform.Actor) {
		w.Header().Set("Cache-Control", "no-store")
		p, err := i.Profile(r.Context(), a.StudioID)
		respond(w, map[string]string{"studio_id": a.StudioID, "guest_id": a.GuestID, "studio_name": p.Name, "timezone": p.Timezone}, err)
	}))
}

type profileReader interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

// Profile is the Booking-side lookup for Checkout's studio-specific payment profile.
func (i Inventory) Profile(ctx context.Context, studio string) (StudioProfile, error) {
	return readProfile(ctx, i.DB, studio)
}

func readProfile(ctx context.Context, db profileReader, id string) (StudioProfile, error) {
	var p StudioProfile
	err := db.QueryRowContext(ctx, `SELECT st.id,COALESCE(st.display_name,st.id),st.timezone,COALESCE(st.payment_profile_id,''),
 EXISTS(SELECT FROM booking.sessions s WHERE s.studio_id=st.id AND s.service_id IS NOT NULL)
 FROM booking.inventory_studios st WHERE st.id=$1`, id).Scan(&p.StudioID, &p.Name, &p.Timezone, &p.PaymentProfileID, &p.Configured)
	return p, err
}

func provisionStudio(ctx context.Context, tx *sql.Tx, id string, in studioSetup) error {
	var valid bool
	if err := tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT FROM pg_timezone_names WHERE name=$1)", in.Timezone).Scan(&valid); err != nil {
		return err
	}
	if !valid {
		return inputError("Неизвестный часовой пояс. Укажите имя IANA, например Europe/Moscow.")
	}
	hash := sha256.Sum256([]byte(in.AdminToken))
	res, err := tx.ExecContext(ctx, `INSERT INTO booking.inventory_studios(id,display_name,timezone,payment_profile_id)
 VALUES($1,$2,$3,$4) ON CONFLICT(id) DO NOTHING`, id, in.Name, in.Timezone, in.PaymentProfileID)
	if err != nil {
		return err
	}
	count, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if count == 0 {
		var same bool
		err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT FROM booking.inventory_studios st
 JOIN booking.access_sessions a ON a.studio_id=st.id WHERE st.id=$1 AND st.display_name=$2 AND st.timezone=$3
 AND st.payment_profile_id=$4 AND a.role='studio' AND a.token_hash=$5)`, id, in.Name, in.Timezone, in.PaymentProfileID, hash[:]).Scan(&same)
		if err != nil {
			return err
		}
		if !same {
			return ErrCommandConflict
		}
		return nil
	}
	res, err = tx.ExecContext(ctx, `INSERT INTO booking.access_sessions(token_hash,studio_id,role) VALUES($1,$2,'studio')
 ON CONFLICT(token_hash) DO NOTHING`, hash[:], id)
	if err != nil {
		return err
	}
	count, err = res.RowsAffected()
	if err == nil && count == 0 {
		return ErrCommandConflict
	}
	return err
}

func (in catalog) validate() error {
	services := make(map[string]bool, len(in.Services))
	for _, s := range in.Services {
		if services[s.ServiceID] || strings.TrimSpace(s.Name) == "" {
			return inputError("Услугам нужны разные идентификаторы и непустые названия.")
		}
		services[s.ServiceID] = true
	}
	sessions := make(map[string]bool, len(in.Sessions))
	for _, s := range in.Sessions {
		if sessions[s.Ref] || !services[s.ServiceID] || s.Deposit > s.Price {
			return inputError(fmt.Sprintf("Занятие %s: проверьте уникальность ref, услугу и размер предоплаты.", s.Ref))
		}
		sessions[s.Ref] = true
		refs := make(map[string]bool, len(s.Bookings))
		remaining := s.Capacity
		for _, b := range s.Bookings {
			if refs[b.Ref] || b.Seats > remaining {
				return inputError(fmt.Sprintf("Занятие %s: повтор записи или превышена вместимость.", s.Ref))
			}
			refs[b.Ref] = true
			remaining -= b.Seats
		}
	}
	return nil
}

func importCatalog(ctx context.Context, tx *sql.Tx, a platform.Actor, _ string, in catalog) (any, error) {
	if err := in.validate(); err != nil {
		return nil, err
	}
	body, err := json.Marshal(in)
	if err != nil {
		return nil, err
	}
	var same, occupied bool
	err = tx.QueryRowContext(ctx, `SELECT COALESCE(onboarding_catalog=$2::jsonb,false), onboarding_catalog IS NOT NULL
 OR EXISTS(SELECT FROM booking.services WHERE studio_id=$1) OR EXISTS(SELECT FROM booking.sessions WHERE studio_id=$1)
 FROM booking.inventory_studios WHERE id=$1`, a.StudioID, string(body)).Scan(&same, &occupied)
	if err != nil {
		return nil, err
	}
	if same {
		return readProfile(ctx, tx, a.StudioID)
	}
	if occupied {
		return nil, ErrCommandConflict
	}
	for _, s := range in.Services {
		if _, err := tx.ExecContext(ctx, "INSERT INTO booking.services(studio_id,id,display_name) VALUES($1,$2,$3)", a.StudioID, s.ServiceID, s.Name); err != nil {
			return nil, err
		}
	}
	for _, s := range in.Sessions {
		// Local source references can repeat across studios and across sessions for bookings.
		id := a.StudioID + "." + s.Ref
		_, err := tx.ExecContext(ctx, `INSERT INTO booking.sessions(id,studio_id,service_id,starts_at,capacity,price_per_seat,deposit_per_seat)
 VALUES($1,$2,$3,$4,$5,$6,$7)`, id, a.StudioID, s.ServiceID, s.StartsAt, s.Capacity, s.Price, s.Deposit)
		if err != nil {
			return nil, err
		}
		for _, b := range s.Bookings {
			if _, err := tx.ExecContext(ctx, "INSERT INTO booking.original_bookings(id,session_id,seats) VALUES($1,$2,$3)", id+"."+b.Ref, id, b.Seats); err != nil {
				return nil, err
			}
		}
	}
	if _, err := tx.ExecContext(ctx, "UPDATE booking.inventory_studios SET onboarding_catalog=$2 WHERE id=$1", a.StudioID, string(body)); err != nil {
		return nil, err
	}
	return readProfile(ctx, tx, a.StudioID)
}

type guestInvitation struct {
	GuestID string `json:"guest_id"`
}

func issueGuestSession(ctx context.Context, tx *sql.Tx, a platform.Actor, _ string, in guestInvitation) (any, error) {
	p, err := readProfile(ctx, tx, a.StudioID)
	if err != nil {
		return nil, err
	}
	if !p.Configured {
		return nil, inputError("Сначала загрузите занятия студии.")
	}
	var key [32]byte
	rand.Read(key[:])
	token := hex.EncodeToString(key[:])
	hash := sha256.Sum256([]byte(token))
	_, err = tx.ExecContext(ctx, `INSERT INTO booking.access_sessions(token_hash,studio_id,role,guest_id)
 VALUES($1,$2,'guest',$3)`, hash[:], a.StudioID, in.GuestID)
	if err != nil {
		return nil, err
	}
	return map[string]string{"studio_id": a.StudioID, "guest_id": in.GuestID, "guest_token": token}, nil
}
