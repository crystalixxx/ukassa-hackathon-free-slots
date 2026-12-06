package agent

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"freeslot.local/app/api"
	"freeslot.local/app/internal/platform"
	js "github.com/santhosh-tekuri/jsonschema/v6"
)

type chat struct {
	db     *sql.DB
	events *js.Schema
	tools  BookingTools
	model  *Model
}

func Register(mux *http.ServeMux, db *sql.DB, tools BookingTools, guests platform.SessionLookup, model ...*Model) {
	// Compile the checked-in event schema once at service startup.
	doc, err := js.UnmarshalJSON(strings.NewReader(api.OpenAPI))
	if err != nil {
		panic(err)
	}
	c := js.NewCompiler()
	c.AssertFormat()
	const base = "urn:freeslot:openapi"
	if err := c.AddResource(base, doc); err != nil {
		panic(err)
	}
	schema, err := c.Compile(base + "#/components/schemas/Event")
	if err != nil {
		panic(err)
	}
	h := chat{db: db, events: schema, tools: tools}
	if len(model) > 0 {
		h.model = model[0]
	}
	mux.HandleFunc("GET /guest/messages", platform.WithSession(platform.GuestRole, guests, h.history))
	mux.HandleFunc("POST /guest/messages", platform.WithSession(platform.GuestRole, guests, h.send))
	mux.HandleFunc("POST /internal/events", platform.Authorized(platform.ServiceToken(), h.receive))
}

func (h chat) history(w http.ResponseWriter, r *http.Request, a platform.Actor) {
	after := r.URL.Query().Get("after")
	var seq int64
	if after != "" {
		err := h.db.QueryRowContext(r.Context(), "SELECT seq FROM agent.messages WHERE studio_id=$1 AND guest_id=$2 AND id=$3", a.StudioID, a.GuestID, after).Scan(&seq)
		if errors.Is(err, sql.ErrNoRows) {
			platform.Error(w, 400, "validation_failed", "Неизвестный курсор.")
			return
		}
		if err != nil {
			platform.DBError(w, err)
			return
		}
	}
	thread := r.URL.Query().Get("request_id")
	var offers, bookings []string
	if thread != "" && thread != "archive" {
		context, err := h.tools.GuestContext(r.Context(), a)
		if err != nil {
			h.scopedFailure(w, err)
			return
		}
		if _, ok := context.thread(thread); !ok {
			platform.Error(w, 404, "not_found", "Заявка не найдена.")
			return
		}
		_, offers, bookings = context.forThread(thread)
	}
	rows, err := h.db.QueryContext(r.Context(), `SELECT id,body FROM agent.messages WHERE studio_id=$1 AND guest_id=$2 AND seq>$3`+scopeSQL+` ORDER BY seq LIMIT 100`, a.StudioID, a.GuestID, seq, thread, arrayJSON(offers), arrayJSON(bookings))
	if err != nil {
		platform.DBError(w, err)
		return
	}
	defer rows.Close()
	msgs := []json.RawMessage{}
	for rows.Next() {
		var raw []byte
		if err := rows.Scan(&after, &raw); err != nil {
			platform.DBError(w, err)
			return
		}
		msgs = append(msgs, raw)
	}
	if err := rows.Err(); err != nil {
		platform.DBError(w, err)
		return
	}
	platform.JSON(w, 200, map[string]any{"messages": msgs, "next_cursor": after, "chat_available": h.model != nil})
}

// Serialize chat appends so a committed cursor never skips an earlier, uncommitted row.
func appendMessage(ctx context.Context, tx *sql.Tx, a platform.Actor, m Msg) (bool, error) {
	_, err := tx.ExecContext(ctx, "SELECT pg_advisory_xact_lock(hashtext($1),hashtext($2))", a.StudioID, a.GuestID)
	if err != nil {
		return false, err
	}
	raw, err := json.Marshal(m)
	if err != nil {
		return false, err
	}
	res, err := tx.ExecContext(ctx, `INSERT INTO agent.messages (studio_id,guest_id,id,body) VALUES($1,$2,$3,$4)
 ON CONFLICT (studio_id,guest_id,id) DO NOTHING`, a.StudioID, a.GuestID, m.MessageID, string(raw))
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	if err != nil || n > 0 {
		return n > 0, err
	}
	var same bool
	err = tx.QueryRowContext(ctx, "SELECT body=$4::jsonb FROM agent.messages WHERE studio_id=$1 AND guest_id=$2 AND id=$3", a.StudioID, a.GuestID, m.MessageID, string(raw)).Scan(&same)
	if err != nil {
		return false, err
	}
	if !same {
		return false, errConflict
	}
	return false, nil
}

var errConflict = errors.New("identifier already used with a different payload")

func complete(w http.ResponseWriter, tx *sql.Tx, err error, result any) {
	if err == nil {
		err = tx.Commit()
	}
	if errors.Is(err, errConflict) {
		platform.Error(w, 409, "command_conflict", "Идентификатор уже использован для других данных.")
		return
	}
	if err != nil {
		platform.DBError(w, err)
		return
	}
	platform.JSON(w, 200, result)
}
func (h chat) send(w http.ResponseWriter, r *http.Request, actor platform.Actor) {
	var body sendInput
	if !platform.Read(w, r, &body) {
		return
	}
	if body.ID == "" || len(body.ID) > 128 || strings.HasPrefix(body.ID, "agent:") || body.Text == nil || strings.TrimSpace(*body.Text) == "" || len(*body.Text) > 4000 {
		platform.Error(w, 400, "validation_failed", "Нужны message_id и text.")
		return
	}
	if len(body.RequestID) > 128 || body.RequestID == "archive" || (body.Choice != "" && (body.RequestID == "" || body.InReplyTo == "" || (body.Choice != "add" && body.Choice != "replace"))) {
		platform.Error(w, 400, "validation_failed", "Проверьте выбранную заявку.")
		return
	}
	text := strings.TrimSpace(*body.Text)
	body.Text = &text
	if h.model != nil && strings.TrimSpace(*body.Text) != "/offers" {
		h.liveTurn(w, r, actor, body)
		return
	}
	if body.RequestID != "" {
		g, err := h.tools.GuestContext(r.Context(), actor)
		if err != nil {
			h.scopedFailure(w, err)
			return
		}
		if _, ok := g.thread(body.RequestID); !ok {
			platform.Error(w, 404, "not_found", "Заявка не найдена.")
			return
		}
	}
	var replies []Msg
	if strings.TrimSpace(*body.Text) == "/offers" {
		// A read-only tool may be retried. Never hold a DB transaction during HTTP.
		replies = offerReplies(r.Context(), h.tools, actor, body.RequestID)
	} else {
		replies = []Msg{{MessageID: "agent:" + body.ID, Kind: "text", Role: "agent",
			Text: "Чат с ИИ сейчас недоступен. Заполните форму «Заявка на занятие». Предложения появятся здесь."}}
	}
	tx, err := h.db.BeginTx(r.Context(), nil)
	if err != nil {
		platform.DBError(w, err)
		return
	}
	defer tx.Rollback()
	inserted, err := appendMessage(r.Context(), tx, actor, Msg{MessageID: body.ID, Kind: "text", Role: "guest", Text: *body.Text, RequestID: body.RequestID})
	if err == nil && inserted {
		for _, reply := range replies {
			reply.RequestID = body.RequestID
			if _, err = appendMessage(r.Context(), tx, actor, reply); err != nil {
				break
			}
		}
	}
	complete(w, tx, err, map[string]string{"message_id": body.ID})
}
