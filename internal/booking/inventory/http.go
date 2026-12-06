package inventory

import (
	"bytes"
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

type endpoint[T any] func(context.Context, *sql.Tx, platform.Actor, string, T) (any, error)

func (i Inventory) Register(mux *http.ServeMux) {
	doc, err := js.UnmarshalJSON(strings.NewReader(api.OpenAPI))
	if err != nil {
		panic(err)
	}
	c := js.NewCompiler()
	c.AssertFormat()
	if err := c.AddResource("urn:freeslot:openapi", doc); err != nil {
		panic(err)
	}
	i.registerOnboarding(mux, c)
	i.registerGuestWaitlist(mux, c)
	registerInput(mux, i, c, "POST /studio/sessions/{id}/quota", true, i.changeQuota)
	mux.HandleFunc("GET /guest/offers", i.authorized("/guest/offers", func(w http.ResponseWriter, r *http.Request, a platform.Actor) {
		w.Header().Set("Cache-Control", "no-store")
		offers, err := i.openOffers(r.Context(), i.DB, a)
		respond(w, map[string]any{"offers": offers, "accepts_deposits": i.acceptsDeposits(a.StudioID)}, err)
	}))
	mux.HandleFunc("GET /studio/waitlist", i.authorized("/studio/waitlist", func(w http.ResponseWriter, r *http.Request, a platform.Actor) {
		w.Header().Set("Cache-Control", "no-store")
		requests, err := i.waitlist(r.Context(), a.StudioID)
		respond(w, map[string]any{"requests": requests}, err)
	}))
	registerInput(mux, i, c, "POST /internal/wait-requests", true, i.saveRequest)
	registerInput(mux, i, c, "PATCH /internal/wait-requests/{id}", true, i.saveRequest)
	registerInput(mux, i, c, "POST /internal/tools/search_alternatives", false, i.search)
	registerInput(mux, i, c, "POST /internal/tools/switch_offer", true, i.switchOffer)
	registerInput(mux, i, c, "POST /guest/offers/{id}/decline", true, i.decline)
	registerInput(mux, i, c, "POST /internal/offers/{id}/decline", true, i.decline)
	mux.HandleFunc("GET /internal/guest-context", i.authorized("/internal/guest-context", func(w http.ResponseWriter, r *http.Request, a platform.Actor) {
		var result guestContext
		tx, err := i.DB.BeginTx(r.Context(), &sql.TxOptions{ReadOnly: true, Isolation: sql.LevelRepeatableRead})
		if err == nil {
			defer tx.Rollback()
			result, err = i.contextForGuest(r.Context(), tx, a)
			if err == nil {
				err = tx.Commit()
			}
		}
		respond(w, result, err)
	}))
}

func (i Inventory) authorized(path string, next platform.ActorHandler) http.HandlerFunc {
	if strings.HasPrefix(path, "/internal/") {
		return platform.Authorized(platform.ServiceToken(), func(w http.ResponseWriter, r *http.Request) {
			a := platform.Actor{StudioID: r.Header.Get("X-Studio-ID"), GuestID: r.Header.Get("X-Guest-ID")}
			if strings.TrimSpace(a.StudioID) == "" || strings.TrimSpace(a.GuestID) == "" {
				platform.Error(w, 403, "forbidden", "Для инструмента нужны студия и гость.")
				return
			}
			next(w, r, a)
		})
	}
	role := platform.GuestRole
	if strings.HasPrefix(path, "/studio/") {
		role = platform.StudioRole
	}
	return platform.WithSession(role, platform.DatabaseSessions(i.DB, role), next)
}

func schemaFor(c *js.Compiler, pattern string) *js.Schema {
	method, path, _ := strings.Cut(pattern, " ")
	pointer := "urn:freeslot:openapi#/paths/" + strings.ReplaceAll(path, "/", "~1") + "/" + strings.ToLower(method) + "/requestBody/content/application~1json/schema"
	schema, err := c.Compile(pointer)
	if err != nil {
		panic(err)
	}
	return schema
}

func readInput[T any](w http.ResponseWriter, r *http.Request, schema *js.Schema, input *T) (json.RawMessage, string, bool) {
	var raw json.RawMessage
	if !platform.Read(w, r, &raw) {
		return nil, "", false
	}
	value, err := js.UnmarshalJSON(bytes.NewReader(raw))
	if err != nil || schema.Validate(value) != nil || json.Unmarshal(raw, input) != nil {
		respond(w, nil, errInvalid)
		return nil, "", false
	}
	key, _ := value.(map[string]any)["command_id"].(string)
	return raw, key, true
}

func registerInput[T any](mux *http.ServeMux, i Inventory, c *js.Compiler, pattern string, isCommand bool, fn endpoint[T]) {
	_, path, _ := strings.Cut(pattern, " ")
	schema := schemaFor(c, pattern)
	mux.HandleFunc(pattern, i.authorized(path, func(w http.ResponseWriter, r *http.Request, a platform.Actor) {
		w.Header().Set("Cache-Control", "no-store")
		var input T
		raw, key, ok := readInput(w, r, schema, &input)
		if !ok {
			return
		}
		ctx := r.Context()
		var result any
		err := i.transaction(ctx, a.StudioID, func(tx *sql.Tx) error {
			call := func() (any, error) { return fn(ctx, tx, a, r.PathValue("id"), input) }
			var err error
			if isCommand {
				result, err = runCommand(ctx, tx, a, key, pattern+" "+r.PathValue("id"), raw, call)
			} else {
				result, err = call()
			}
			return err
		})
		respond(w, result, err)
	}))
}

func runCommand(ctx context.Context, tx *sql.Tx, a platform.Actor, key, op string, raw json.RawMessage, call func() (any, error)) (any, error) {
	var cached json.RawMessage
	var same bool
	err := tx.QueryRowContext(ctx, `SELECT operation=$4 AND input=$5::jsonb,result FROM booking.inventory_commands
 WHERE studio_id=$1 AND guest_id=$2 AND command_id=$3`, a.StudioID, a.GuestID, key, op, string(raw)).Scan(&same, &cached)
	if err == nil {
		if !same {
			return nil, ErrCommandConflict
		}
		return cached, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}
	result, err := call()
	if err != nil {
		return nil, err
	}
	body, err := json.Marshal(result)
	if err != nil {
		return nil, err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO booking.inventory_commands(studio_id,guest_id,command_id,operation,input,result)
 VALUES($1,$2,$3,$4,$5,$6)`, a.StudioID, a.GuestID, key, op, string(raw), string(body))
	return result, err
}

func respond(w http.ResponseWriter, result any, err error) {
	var invalid inputError
	switch {
	case err == nil:
		platform.JSON(w, 200, result)
	case errors.As(err, &invalid):
		platform.Error(w, 400, "validation_failed", string(invalid))
	case errors.Is(err, errInvalid):
		platform.Error(w, 400, "validation_failed", "Проверьте параметры запроса.")
	case errors.Is(err, ErrOfferNotFound), errors.Is(err, sql.ErrNoRows):
		platform.Error(w, 404, "not_found", "Запись не найдена.")
	case errors.Is(err, ErrStaleVersion):
		platform.Error(w, 409, "stale_version", "Условия изменились.")
	case errors.Is(err, ErrOfferExpired):
		platform.Error(w, 409, "offer_expired", "Срок предложения истёк.")
	case errors.Is(err, ErrDepositsUnavailable):
		platform.Error(w, 503, "payment_unavailable", "Студия пока не принимает предоплату. Ваша заявка остаётся в очереди.")
	case errors.Is(err, errAlreadyWaiting):
		platform.Error(w, 409, "already_waiting", "У вас уже есть заявка на это занятие. Откройте её в разделе «Мои заявки».")
	case errors.Is(err, errQuota):
		platform.Error(w, 409, "quota_unavailable", "Остаток мест изменился или мест недостаточно. Проверьте расписание.")
	case errors.Is(err, ErrPlacesUnavailable):
		platform.Error(w, 409, "places_unavailable", "Предложение недоступно для группы.")
	case errors.Is(err, ErrCommandConflict):
		platform.Error(w, 409, "command_conflict", "Ключ уже использован для другой команды.")
	default:
		platform.DBError(w, err)
	}
}
