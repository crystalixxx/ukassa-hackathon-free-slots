package agent

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"unicode"

	"freeslot.local/app/internal/booking/inventory"
	"freeslot.local/app/internal/platform"
)

func (g GuestContext) thread(id string) (inventory.RequestThread, bool) {
	for _, t := range g.Threads {
		if t.RequestID == id {
			return t, true
		}
	}
	return inventory.RequestThread{}, false
}

// Match historic offer and checkout events by their original Booking IDs.
// Free text written before request threads stays in the read-only archive.
func (g GuestContext) forThread(id string) (GuestContext, []string, []string) {
	out := GuestContext{Timezone: g.Timezone, Services: g.Services, AcceptsDeposits: g.AcceptsDeposits}
	for _, r := range g.Requests {
		if r.RequestID == id {
			out.Requests = append(out.Requests, r)
		}
	}
	offers, bookings := []string{}, []string{}
	ids := map[string]bool{}
	for _, o := range g.OfferStates {
		if o.RequestID != id {
			continue
		}
		ids[o.OfferID] = true
		offers = append(offers, o.OfferID)
		if o.BookingID != "" {
			bookings = append(bookings, o.BookingID)
		}
	}
	for _, q := range g.Offers {
		if ids[q.OfferID] {
			out.Offers = append(out.Offers, q)
		}
	}
	return out, offers, bookings
}

const scopeSQL = ` AND ($4='' OR body->>'request_id'=$4 OR
 (body->>'request_id' IS NULL AND (body->'offer'->>'offer_id' IN (SELECT jsonb_array_elements_text($5::jsonb)) OR body->>'booking_id' IN (SELECT jsonb_array_elements_text($6::jsonb)))) OR
 ($4='archive' AND body->>'request_id' IS NULL AND NOT(body ? 'offer') AND NOT(body ? 'booking_id')))`

func arrayJSON(list []string) string {
	if len(list) == 0 {
		return "[]"
	}
	raw, _ := json.Marshal(list)
	return string(raw)
}

// A plain "I want X" never authorizes removing the current activity. Require
// an explicit replacement or addition cue even if the classifier picks one.
func activityRelation(text, predicted, currentName string) string {
	words := strings.FieldsFunc(strings.ToLower(strings.ReplaceAll(text, "ё", "е")), func(r rune) bool { return !unicode.IsLetter(r) })
	phrase := " " + strings.Join(words, " ") + " "
	for _, w := range []string{"не", "если", "или", "может", "можно"} {
		if strings.Contains(phrase, " "+w+" ") {
			return ""
		}
	}
	if strings.Contains(text, "?") {
		return ""
	}
	if strings.Contains(phrase, " вместо ") || strings.Contains(phrase, " замени ") || strings.Contains(phrase, " заменить ") || strings.Contains(phrase, " поменяй ") {
		if predicted == "replace" && !strings.Contains(phrase, " вместо ") {
			return "replace"
		}
		// Recognize a direct reference to the current activity, including common inflections.
		// Leave ambiguous mentions (e.g. replacing a weekday) to the confirmation buttons.
		nameWords := strings.FieldsFunc(strings.ToLower(strings.ReplaceAll(currentName, "ё", "е")), func(r rune) bool { return !unicode.IsLetter(r) })
		for i, w := range words {
			if w != "вместо" || i+1 == len(words) {
				continue
			}
			if words[i+1] == "этого" || words[i+1] == "нее" || words[i+1] == "него" {
				return "replace"
			}
			old := []rune(words[i+1])
			for _, name := range nameWords {
				n := []rune(name)
				if len(old) >= 4 && len(n) >= 4 && string(old[:4]) == string(n[:4]) {
					return "replace"
				}
			}
		}
	}
	if strings.Contains(phrase, " еще ") || strings.Contains(phrase, " тоже ") || strings.Contains(phrase, " оставь оба ") || strings.Contains(phrase, " отдельную заявку ") || strings.Contains(phrase, " добавь ") || strings.Contains(phrase, " дополнительно ") {
		return "add"
	}
	return ""
}

func (h chat) scopedTurn(ctx context.Context, tx *sql.Tx, a platform.Actor, id string, input sendInput, state *turnState, guest GuestContext, thread inventory.RequestThread, history []modelMessage, bookingID string) (Msg, *turnState, error) {
	reply := Msg{MessageID: "agent:" + id, Kind: "text", Role: "agent", RequestID: thread.RequestID}
	current, _, _ := guest.forThread(thread.RequestID)
	*state = state.editableDraft(current.Requests)
	if state.Draft.ServiceID == "" {
		state.Draft.ServiceID = thread.ServiceID
	}
	var result decision
	if input.Choice != "" {
		if state.Pending == nil || input.InReplyTo != state.PendingMessage {
			reply.Text = "Этот выбор уже изменился. Укажите занятие ещё раз."
			return reply, nil, nil
		}
		result = decision{Action: "draft", Relation: input.Choice, Patch: *state.Pending}
	} else {
		var err error
		result, err = h.model.decide(ctx, map[string]any{"state": state, "booking": current, "thread": thread, "has_booking": bookingID != ""}, history, *input.Text)
		if err != nil {
			return reply, nil, err
		}
	}
	if result.Action == "draft" && thread.ServiceID == "" && thread.Status == "draft" && result.Patch.ServiceID != "" {
		for _, service := range guest.Services {
			if service.ServiceID != result.Patch.ServiceID {
				continue
			}
			bound, err := h.tools.StartThread(ctx, a, inventory.StartThread{
				CommandID: "bind:" + id, DraftID: thread.RequestID, ServiceID: service.ServiceID,
			})
			if err != nil {
				return reply, nil, err
			}
			if bound.RequestID != thread.RequestID {
				reply.Text = "У вас уже есть заявка на «" + service.Name + "». Откройте её, чтобы изменить пожелания."
				reply.TargetRequestID = bound.RequestID
				return reply, nil, nil
			}
			thread = bound
			break
		}
	}
	if result.Action == "draft" && thread.ServiceID != "" && result.Patch.ServiceID != "" && result.Patch.ServiceID != thread.ServiceID {
		var name string
		for _, s := range guest.Services {
			if s.ServiceID == result.Patch.ServiceID {
				name = s.Name
				break
			}
		}
		if name == "" {
			reply.Text = "Такого занятия нет в каталоге этой студии."
			return reply, nil, nil
		}
		if input.Choice == "" {
			var currentName string
			for _, s := range guest.Services {
				if s.ServiceID == thread.ServiceID {
					currentName = s.Name
					break
				}
			}
			result.Relation = activityRelation(*input.Text, result.Relation, currentName)
		}
		if result.Relation != "add" && result.Relation != "replace" {
			state.Pending = &result.Patch
			state.PendingMessage = reply.MessageID
			reply.SuggestedServiceID = result.Patch.ServiceID
			reply.Text = "Добавить отдельную заявку на «" + name + "» или заменить текущую?"
			if thread.Status != "waiting" && thread.Status != "draft" {
				reply.Text = "Открыть отдельную заявку на «" + name + "»?"
			}
			return reply, nil, nil
		}
		start := inventory.StartThread{CommandID: "thread:" + id, ServiceID: result.Patch.ServiceID}
		if result.Relation == "replace" && (thread.Status == "waiting" || thread.Status == "draft") {
			start.Replaces = thread.RequestID
		}
		next, err := h.tools.StartThread(ctx, a, start)
		if err != nil {
			return reply, nil, err
		}
		state.Pending = nil
		state.PendingMessage = ""
		nextState, _, _, err := loadTurn(ctx, tx, a, next.RequestID, nil, nil)
		if err != nil {
			return reply, nil, err
		}
		nextReply, err := h.execute(ctx, a, id, result, GuestContext{Services: guest.Services, Timezone: guest.Timezone, AcceptsDeposits: guest.AcceptsDeposits}, &nextState, "", next.RequestID)
		if err != nil {
			return reply, nil, err
		}
		nextReply.RequestID = next.RequestID
		return nextReply, &nextState, nil
	}
	if result.Action == "draft" && thread.Status != "draft" && thread.Status != "waiting" {
		reply.Text = "Эта заявка закрыта для изменений. Для нового посещения создайте отдельную заявку."
		return reply, nil, nil
	}
	state.Pending = nil
	state.PendingMessage = ""
	reply, err := h.execute(ctx, a, id, result, current, state, bookingID, thread.RequestID)
	reply.RequestID = thread.RequestID
	return reply, nil, err
}

func saveState(ctx context.Context, tx *sql.Tx, a platform.Actor, thread string, state turnState) error {
	raw, err := json.Marshal(state)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO agent.turn_state(studio_id,guest_id,thread_id,body) VALUES($1,$2,$3,$4)
 ON CONFLICT(studio_id,guest_id,thread_id) DO UPDATE SET body=excluded.body`, a.StudioID, a.GuestID, thread, string(raw))
	return err
}

func (h chat) scopedFailure(w http.ResponseWriter, err error) {
	var failure *BookingError
	if errors.As(err, &failure) && failure.Status >= 400 && failure.Status < 500 {
		platform.Error(w, failure.Status, failure.Code, failure.Message)
		return
	}
	turnFailure(w, "обработка сообщения", err)
}
