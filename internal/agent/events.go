package agent

import (
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"

	"freeslot.local/app/internal/booking/checkout"
	"freeslot.local/app/internal/booking/inventory"
	"freeslot.local/app/internal/events"
	"freeslot.local/app/internal/platform"
)

func (h chat) receive(w http.ResponseWriter, r *http.Request) {
	var raw json.RawMessage
	if !platform.Read(w, r, &raw) {
		return
	}
	var value any
	if err := json.Unmarshal(raw, &value); err != nil || h.events.Validate(value) != nil {
		platform.Error(w, 400, "validation_failed", "Событие не соответствует схеме Event.")
		return
	}
	var e events.Event
	if err := json.Unmarshal(raw, &e); err != nil {
		platform.Error(w, 400, "validation_failed", "Ошибка полей события.")
		return
	}
	ctx := r.Context()
	tx, err := h.db.BeginTx(ctx, nil)
	if err != nil {
		platform.DBError(w, err)
		return
	}
	defer tx.Rollback()
	var inserted string
	err = tx.QueryRowContext(ctx, "INSERT INTO agent.inbox (event_id,event) VALUES($1,$2) ON CONFLICT DO NOTHING RETURNING event_id", e.EventID, string(raw)).Scan(&inserted)
	if errors.Is(err, sql.ErrNoRows) {
		var same bool
		err = tx.QueryRowContext(ctx, "SELECT event=$2::jsonb FROM agent.inbox WHERE event_id=$1", e.EventID, string(raw)).Scan(&same)
		if err == nil && !same {
			err = errConflict
		}
	} else if err == nil {
		msg, decodeErr := eventMessage(e)
		if decodeErr != nil {
			platform.Error(w, 400, "validation_failed", "Ошибка данных сообщения.")
			return
		}
		_, err = appendMessage(ctx, tx, platform.Actor{StudioID: e.StudioID, GuestID: e.GuestID}, msg)
	}
	if err != nil {
		complete(w, tx, err, nil)
		return
	}
	if err := tx.Commit(); err != nil {
		platform.DBError(w, err)
		return
	}
	// Outbox retries can repeat this request after the inbox transaction commits.
	// Booking deduplicates issuance by booking ID.
	if e.Type == "CheckoutAuthorized" && h.tools != nil {
		actor := platform.Actor{StudioID: e.StudioID, GuestID: e.GuestID}
		_, err := h.tools.IssueDepositInvoice(ctx, actor, e.AggregateID, e.EventID)
		var failure *BookingError
		if err != nil && !(errors.As(err, &failure) && (failure.Status == http.StatusNotImplemented || failure.Status == http.StatusNotFound)) {
			platform.Error(w, 503, "payment_unavailable", "Не удалось запланировать выпуск счёта.")
			return
		}
	}
	platform.JSON(w, 200, map[string]bool{"ok": true})
}
func eventMessage(e events.Event) (Msg, error) {
	m := Msg{MessageID: rand.Text()}
	switch e.Type {
	case "OfferReady":
		m.Kind = "offer"
		m.Text = "Освободились места."
		m.Offer = new(inventory.Quote)
		if err := json.Unmarshal(e.Payload, m.Offer); err != nil {
			return m, err
		}
		if m.Offer.OfferID != e.AggregateID {
			return m, errors.New("offer ID mismatch")
		}
	case "CheckoutAuthorized", "InvoiceReady", "BookingConfirmed":
		var p struct {
			Booking string `json:"booking_id"`
		}
		if err := json.Unmarshal(e.Payload, &p); err != nil {
			return m, err
		}
		if p.Booking != e.AggregateID {
			return m, errors.New("booking ID mismatch")
		}
		m.BookingID = p.Booking
		switch e.Type {
		case "CheckoutAuthorized":
			m.Kind = "text"
			m.Role = "agent"
			m.Text = "Места зарезервированы."
		case "InvoiceReady":
			m.Kind = "invoice"
			m.Text = "Счёт готов."
			m.Invoice = new(checkout.Invoice)
			if err := json.Unmarshal(e.Payload, m.Invoice); err != nil {
				return m, err
			}
		case "BookingConfirmed":
			m.Kind = "confirmation"
			m.Text = "Бронь подтверждена."
		}
	}
	return m, nil
}
