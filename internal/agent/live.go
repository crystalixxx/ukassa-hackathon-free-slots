package agent

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"log"
	"net/http"

	"freeslot.local/app/internal/booking/inventory"
	"freeslot.local/app/internal/platform"
)

type sendInput struct {
	ID        string  `json:"message_id"`
	Text      *string `json:"text"`
	RequestID string  `json:"request_id,omitempty"`
	Choice    string  `json:"choice,omitempty"`
	InReplyTo string  `json:"in_reply_to,omitempty"`
}

func (h chat) decideTurn(ctx context.Context, state *turnState, guest GuestContext, thread inventory.RequestThread, history []modelMessage, text string, hasBooking bool) (decision, error) {
	if result, handled := localTurn(state, text); handled {
		return result, nil
	}
	modelState := *state
	modelState.GuestName, modelState.GuestPhone = "", ""
	for i := range history {
		history[i].Content = phoneCandidate.ReplaceAllString(history[i].Content, "[номер телефона]")
	}
	return h.model.decide(ctx, map[string]any{"state": modelState, "booking": guest, "thread": thread, "has_booking": hasBooking}, history, phoneCandidate.ReplaceAllString(text, "[номер телефона]"))
}

func (h chat) liveTurn(w http.ResponseWriter, r *http.Request, a platform.Actor, in sendInput) {
	ctx := r.Context()
	tx, err := h.db.BeginTx(ctx, nil)
	if err != nil {
		platform.DBError(w, err)
		return
	}
	defer tx.Rollback()
	// Order turns across replicas. Booking uses its own database role and writes
	// outbox events asynchronously, after returning its command result.
	_, err = tx.ExecContext(ctx, "SELECT pg_advisory_xact_lock(hashtext($1),hashtext($2))", a.StudioID, a.GuestID)
	if err != nil {
		platform.DBError(w, err)
		return
	}
	var raw []byte
	err = tx.QueryRowContext(ctx, "SELECT body FROM agent.messages WHERE studio_id=$1 AND guest_id=$2 AND id=$3", a.StudioID, a.GuestID, in.ID).Scan(&raw)
	if err == nil {
		var m Msg
		if json.Unmarshal(raw, &m) != nil || m.Role != "guest" || m.Text != *in.Text || m.RequestID != in.RequestID || m.Choice != in.Choice || m.InReplyTo != in.InReplyTo {
			platform.Error(w, 409, "command_conflict", "Это сообщение уже использовано.")
			return
		}
		platform.JSON(w, 200, sendResult(in.ID, m.TargetRequestID))
		return
	}
	if !errors.Is(err, sql.ErrNoRows) {
		platform.DBError(w, err)
		return
	}
	guest, err := h.tools.GuestContext(ctx, a)
	if err != nil {
		turnFailure(w, "Booking", err)
		return
	}
	thread, ok := guest.thread(in.RequestID)
	if in.RequestID != "" && !ok {
		platform.Error(w, 404, "not_found", "Заявка не найдена.")
		return
	}
	if in.RequestID == "" && len(guest.Threads) == 1 {
		thread = guest.Threads[0]
	}
	_, offers, bookings := guest.forThread(thread.RequestID)
	state, history, bookingID, err := loadTurn(ctx, tx, a, thread.RequestID, offers, bookings)
	if err != nil {
		platform.DBError(w, err)
		return
	}
	var reply Msg
	var next *turnState
	if thread.RequestID != "" {
		reply, next, err = h.scopedTurn(ctx, tx, a, in.ID, in, &state, guest, thread, history, bookingID)
	} else if len(guest.Threads) > 1 {
		reply = Msg{MessageID: "agent:" + in.ID, Role: "agent", Kind: "text", Text: "Откройте нужную заявку в разделе «Мои заявки»."}
	} else {
		state = state.editableDraft(guest.Requests)
		result, e := h.decideTurn(ctx, &state, guest, thread, history, *in.Text, bookingID != "")
		if e != nil {
			err = e
		} else {
			reply, err = h.execute(ctx, a, in.ID, result, guest, &state, bookingID, "")
			reply.RequestID = state.RequestID
		}
	}
	if err != nil {
		h.scopedFailure(w, err)
		return
	}
	message := Msg{MessageID: in.ID, Kind: "text", Role: "guest", Text: *in.Text, RequestID: in.RequestID, Choice: in.Choice, InReplyTo: in.InReplyTo}
	message.TargetRequestID = reply.RequestID
	if _, err = appendMessage(ctx, tx, a, message); err == nil {
		_, err = appendMessage(ctx, tx, a, reply)
	}
	if err == nil {
		err = saveState(ctx, tx, a, thread.RequestID, state)
	}
	if err == nil && next != nil {
		// Preserve the choice in the source conversation as well as the new reply.
		_, err = appendMessage(ctx, tx, a, Msg{MessageID: "agent:route:" + in.ID, Kind: "text", Role: "agent", RequestID: thread.RequestID, Text: "Открыта отдельная заявка.", TargetRequestID: reply.RequestID})
		if err == nil {
			err = saveState(ctx, tx, a, reply.RequestID, *next)
		}
	}
	complete(w, tx, err, sendResult(in.ID, reply.RequestID))
}

func sendResult(id, thread string) map[string]string {
	result := map[string]string{"message_id": id}
	if thread != "" {
		result["request_id"] = thread
	}
	return result
}

func loadTurn(ctx context.Context, tx *sql.Tx, a platform.Actor, thread string, offers, bookings []string) (turnState, []modelMessage, string, error) {
	var state turnState
	var raw []byte
	err := tx.QueryRowContext(ctx, "SELECT body FROM agent.turn_state WHERE studio_id=$1 AND guest_id=$2 AND thread_id=$3", a.StudioID, a.GuestID, thread).Scan(&raw)
	if err == nil {
		err = json.Unmarshal(raw, &state)
	}
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return state, nil, "", err
	}
	rows, err := tx.QueryContext(ctx, `SELECT body FROM (SELECT seq,body FROM agent.messages WHERE studio_id=$1 AND guest_id=$2 AND seq>$3`+scopeSQL+` ORDER BY seq DESC LIMIT 24) recent ORDER BY seq`, a.StudioID, a.GuestID, 0, thread, arrayJSON(offers), arrayJSON(bookings))
	if err != nil {
		return state, nil, "", err
	}
	defer rows.Close()
	var history []modelMessage
	var booking string
	for rows.Next() {
		var raw []byte
		var m Msg
		if err := rows.Scan(&raw); err != nil {
			return state, nil, "", err
		}
		if err := json.Unmarshal(raw, &m); err != nil {
			return state, nil, "", err
		}
		if m.BookingID != "" {
			booking = m.BookingID
		}
		role := "assistant"
		if m.Role == "guest" {
			role = "user"
		}
		history = append(history, modelMessage{role, m.Text})
	}
	if booking == "" && len(bookings) == 1 {
		booking = bookings[0]
	}
	return state, history, booking, rows.Err()
}
func turnFailure(w http.ResponseWriter, service string, err error) {
	log.Printf("agent turn %s: %v", service, err)
	platform.Error(w, 502, "agent_unavailable", "Не удалось обработать сообщение. Попробуйте ещё раз.")
}
