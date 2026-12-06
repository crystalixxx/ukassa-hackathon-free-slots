package agent

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"hash/fnv"
	"log"
	"net/http"
	"sync"

	"freeslot.local/app/internal/platform"
)

var turnLocks [64]sync.Mutex

func (h chat) liveTurn(w http.ResponseWriter, r *http.Request, actor platform.Actor, id, text string) {
	hash := fnv.New32a()
	_, _ = hash.Write([]byte(actor.StudioID + "\x00" + actor.GuestID))
	mutex := &turnLocks[hash.Sum32()%uint32(len(turnLocks))]
	mutex.Lock()
	defer mutex.Unlock()

	ctx := r.Context()
	var prior []byte
	err := h.db.QueryRowContext(ctx, "SELECT body FROM agent.messages WHERE studio_id=$1 AND guest_id=$2 AND id=$3",
		actor.StudioID, actor.GuestID, id).Scan(&prior)
	if err == nil {
		var original Msg
		if json.Unmarshal(prior, &original) != nil || original.Role != "guest" || original.Text != text {
			platform.Error(w, 409, "command_conflict", "Идентификатор уже использован для других данных.")
			return
		}
		platform.JSON(w, 200, map[string]string{"message_id": id})
		return
	}
	if !errors.Is(err, sql.ErrNoRows) {
		platform.DBError(w, err)
		return
	}

	state, history, bookingID, err := h.loadTurn(ctx, actor)
	if err != nil {
		platform.DBError(w, err)
		return
	}
	guest, err := h.tools.GuestContext(ctx, actor)
	if err != nil {
		turnFailure(w, "Booking context", err)
		return
	}
	state = state.editableDraft(guest.Requests)
	result, handled := localTurn(&state, text)
	if !handled {
		modelState := state
		modelState.GuestName, modelState.GuestPhone = "", ""
		for i := range history {
			history[i].Content = phoneCandidate.ReplaceAllString(history[i].Content, "[номер телефона]")
		}
		result, err = h.model.decide(ctx, map[string]any{
			"state": modelState, "booking": guest, "has_booking": bookingID != "",
		}, history, phoneCandidate.ReplaceAllString(text, "[номер телефона]"))
		if err != nil {
			turnFailure(w, "LLM", err)
			return
		}
	}
	reply, err := h.execute(ctx, actor, id, result, guest, &state, bookingID)
	if err != nil {
		turnFailure(w, "Booking tool", err)
		return
	}

	raw, err := json.Marshal(state)
	if err != nil {
		platform.DBError(w, err)
		return
	}
	tx, err := h.db.BeginTx(ctx, nil)
	if err != nil {
		platform.DBError(w, err)
		return
	}
	defer tx.Rollback()
	inserted, err := appendMessage(ctx, tx, actor, Msg{MessageID: id, Kind: "text", Role: "guest", Text: text})
	if err == nil && inserted {
		_, err = appendMessage(ctx, tx, actor, reply)
		if err == nil {
			_, err = tx.ExecContext(ctx, `INSERT INTO agent.turn_state(studio_id,guest_id,body)
VALUES($1,$2,$3) ON CONFLICT(studio_id,guest_id) DO UPDATE SET body=excluded.body`,
				actor.StudioID, actor.GuestID, string(raw))
		}
	}
	complete(w, tx, err, map[string]string{"message_id": id})
}

func (h chat) loadTurn(ctx context.Context, a platform.Actor) (turnState, []modelMessage, string, error) {
	var state turnState
	var raw []byte
	err := h.db.QueryRowContext(ctx, "SELECT body FROM agent.turn_state WHERE studio_id=$1 AND guest_id=$2",
		a.StudioID, a.GuestID).Scan(&raw)
	if err == nil {
		err = json.Unmarshal(raw, &state)
	}
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return state, nil, "", err
	}

	var bookingID string
	err = h.db.QueryRowContext(ctx, `SELECT body->>'booking_id' FROM agent.messages
WHERE studio_id=$1 AND guest_id=$2 AND body ? 'booking_id' ORDER BY seq DESC LIMIT 1`,
		a.StudioID, a.GuestID).Scan(&bookingID)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return state, nil, "", err
	}

	rows, err := h.db.QueryContext(ctx, `SELECT body FROM (
SELECT seq,body FROM agent.messages WHERE studio_id=$1 AND guest_id=$2 ORDER BY seq DESC LIMIT 24
) recent ORDER BY seq`, a.StudioID, a.GuestID)
	if err != nil {
		return state, nil, "", err
	}
	defer rows.Close()
	var history []modelMessage
	for rows.Next() {
		var message Msg
		if err := rows.Scan(&raw); err != nil {
			return state, nil, "", err
		}
		if err := json.Unmarshal(raw, &message); err != nil {
			return state, nil, "", err
		}
		role := "assistant"
		if message.Role == "guest" {
			role = "user"
		}
		history = append(history, modelMessage{role, message.Text})
	}
	return state, history, bookingID, rows.Err()
}

func turnFailure(w http.ResponseWriter, service string, err error) {
	log.Printf("agent turn %s: %v", service, err)
	platform.Error(w, 502, "agent_unavailable", "Не удалось обработать сообщение. Попробуйте ещё раз.")
}
