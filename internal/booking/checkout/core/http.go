package core

import (
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"mime"
	"net/http"
	"strings"

	"freeslot.local/app/contracts"
)

// ResolveActor authenticates the request and resolves studio/guest from trusted
// session state. For tool routes it must authenticate Agent as well.
type ResolveActor func(*http.Request) (Actor, bool)

func (s *Service) RegisterGuest(mux *http.ServeMux, resolve ResolveActor) {
	mux.HandleFunc("POST /guest/offers/{id}/accept", func(w http.ResponseWriter, r *http.Request) {
		actor, ok := resolve(r)
		if !ok {
			writeFailure(w, http.StatusUnauthorized, "unauthorized", "Войдите, чтобы продолжить.")
			return
		}
		var cmd contracts.AcceptOffer
		if err := decode(w, r, &cmd); err != nil {
			writeCheckoutError(w, ErrInvalidCommand)
			return
		}
		booking, err := s.Accept(r.Context(), actor, r.PathValue("id"), cmd)
		writeBooking(w, booking, err)
	})
	mux.HandleFunc("GET /guest/bookings/{id}", func(w http.ResponseWriter, r *http.Request) {
		actor, ok := resolve(r)
		if !ok {
			writeFailure(w, http.StatusUnauthorized, "unauthorized", "Войдите, чтобы продолжить.")
			return
		}
		booking, err := s.Get(r.Context(), actor, r.PathValue("id"))
		writeBooking(w, booking, err)
	})
}

func (s *Service) RegisterTools(mux *http.ServeMux, resolve ResolveActor) {
	mux.HandleFunc("POST /internal/tools/issue_deposit_invoice", s.tool(resolve, true))
	mux.HandleFunc("POST /internal/tools/check_deposit_invoice", s.tool(resolve, false))
}

func (s *Service) tool(resolve ResolveActor, issue bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		actor, ok := resolve(r)
		if !ok {
			writeFailure(w, http.StatusUnauthorized, "unauthorized", "Нет доступа к инструменту.")
			return
		}
		var input struct {
			BookingID string `json:"booking_id"`
		}
		if err := decode(w, r, &input); err != nil || len(input.BookingID) > 200 ||
			strings.TrimSpace(input.BookingID) == "" {
			writeCheckoutError(w, ErrInvalidCommand)
			return
		}
		var booking contracts.Booking
		var err error
		if issue {
			booking, err = s.Issue(r.Context(), actor, input.BookingID)
		} else {
			booking, err = s.Check(r.Context(), actor, input.BookingID)
		}
		writeBooking(w, booking, err)
	}
}

func decode(w http.ResponseWriter, r *http.Request, target any) error {
	mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || mediaType != "application/json" {
		return ErrInvalidCommand
	}
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		return err
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		return ErrInvalidCommand
	}
	return nil
}

func writeBooking(w http.ResponseWriter, booking contracts.Booking, err error) {
	if err != nil {
		writeCheckoutError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, booking)
}

func writeCheckoutError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, ErrInvalidCommand):
		writeFailure(w, http.StatusBadRequest, ErrInvalidCommand.Error(), "Некорректный запрос бронирования.")
	case errors.Is(err, ErrCommandConflict):
		writeFailure(w, http.StatusConflict, ErrCommandConflict.Error(), "Этот запрос уже использован для другого предложения.")
	case errors.Is(err, ErrOfferVersion):
		writeFailure(w, http.StatusConflict, ErrOfferVersion.Error(), "Условия предложения изменились. Проверьте новую цену.")
	case errors.Is(err, ErrNoSeats):
		writeFailure(w, http.StatusConflict, ErrNoSeats.Error(), "Свободных мест для всей группы уже нет.")
	case errors.Is(err, ErrOfferExpired):
		writeFailure(w, http.StatusGone, ErrOfferExpired.Error(), "Срок действия предложения истёк.")
	case errors.Is(err, ErrNotFound):
		writeFailure(w, http.StatusNotFound, ErrNotFound.Error(), "Предложение или бронь не найдены.")
	case errors.Is(err, ErrPaymentService):
		writeFailure(w, http.StatusServiceUnavailable, ErrPaymentService.Error(), "Платёжный сервис пока недоступен.")
	default:
		slog.Error("checkout HTTP request failed", "error", err)
		writeFailure(w, http.StatusInternalServerError, "internal_error", "Не удалось выполнить запрос. Попробуйте ещё раз.")
	}
}

func writeFailure(w http.ResponseWriter, status int, code, message string) {
	writeJSON(w, status, contracts.Error{Code: code, Message: message})
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(value); err != nil {
		slog.Debug("checkout response interrupted", "error", err)
	}
}
