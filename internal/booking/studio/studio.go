package studio

import (
	"context"
	"database/sql"
	"errors"
	"net/http"

	"freeslot.local/app/internal/booking/checkout"
	"freeslot.local/app/internal/booking/inventory"
	"freeslot.local/app/internal/platform"
)

type Schedule interface {
	Schedule(context.Context, string) ([]inventory.Session, error)
	Cancel(context.Context, string, string, string) error
}
type Report interface {
	Results(context.Context, string) (checkout.Results, error)
}

func Register(mux *http.ServeMux, schedule Schedule, report Report, admins platform.SessionLookup) {
	mux.HandleFunc("GET /studio/schedule", platform.WithSession(platform.StudioRole, admins, func(w http.ResponseWriter, r *http.Request, a platform.Actor) {
		sessions, err := schedule.Schedule(r.Context(), a.StudioID)
		if err != nil {
			platform.DBError(w, err)
			return
		}
		platform.JSON(w, 200, map[string]any{"sessions": sessions})
	}))
	mux.HandleFunc("GET /studio/results", platform.WithSession(platform.StudioRole, admins, func(w http.ResponseWriter, r *http.Request, a platform.Actor) {
		result, err := report.Results(r.Context(), a.StudioID)
		if err != nil {
			platform.DBError(w, err)
			return
		}
		platform.JSON(w, 200, result)
	}))
	mux.HandleFunc("POST /studio/bookings/{id}/cancel", platform.WithSession(platform.StudioRole, admins, func(w http.ResponseWriter, r *http.Request, a platform.Actor) {
		var input struct {
			Command string `json:"command_id"`
		}
		if !platform.Read(w, r, &input) {
			return
		}
		if input.Command == "" {
			platform.Error(w, 400, "validation_failed", "Нужен command_id.")
			return
		}
		err := schedule.Cancel(r.Context(), a.StudioID, r.PathValue("id"), input.Command)
		switch {
		case errors.Is(err, sql.ErrNoRows):
			platform.Error(w, 404, "not_found", "Исходная запись не найдена.")
		case errors.Is(err, inventory.ErrCommandConflict):
			platform.Error(w, 409, "command_conflict", "Ключ уже использован для другой записи.")
		case err != nil:
			platform.DBError(w, err)
		default:
			platform.JSON(w, 200, map[string]bool{"ok": true})
		}
	}))
}
