package inventory

import (
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"net/http"

	"freeslot.local/app/internal/platform"
	js "github.com/santhosh-tekuri/jsonschema/v6"
)

func (i Inventory) registerPublicEntry(mux *http.ServeMux, c *js.Compiler) {
	const route = "POST /public/studios/{id}/session"
	schema := schemaFor(c, route)
	mux.HandleFunc(route, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		studio := r.PathValue("id")
		if !studioSlug.MatchString(studio) {
			platform.Error(w, 404, "not_found", "Студия не найдена. Проверьте ссылку.")
			return
		}
		var in struct {
			BrowserKey string `json:"browser_key"`
		}
		if _, _, ok := readInput(w, r, schema, &in); !ok {
			return
		}
		// The browser supplies 256 random bits. Scope its private credential to
		// this studio even if the same browser key is submitted to another studio.
		digest := sha256.Sum256([]byte("freeslot-public-guest/v1\x00" + studio + "\x00" + in.BrowserKey))
		token := hex.EncodeToString(digest[:])
		hash := sha256.Sum256([]byte(token))
		var name, zone string
		ctx := r.Context()
		err := i.DB.QueryRowContext(ctx, `SELECT COALESCE(display_name,id),timezone
 FROM booking.inventory_studios WHERE id=$1`, studio).Scan(&name, &zone)
		if errors.Is(err, sql.ErrNoRows) {
			platform.Error(w, 404, "not_found", "Студия не найдена. Проверьте ссылку.")
			return
		}
		if err == nil {
			// The primary key also serializes simultaneous first visits from two tabs.
			_, err = i.DB.ExecContext(ctx, `INSERT INTO booking.access_sessions(token_hash,studio_id,role,guest_id)
 VALUES ($1,$2,'guest',$3) ON CONFLICT(token_hash) DO NOTHING`, hash[:], studio, rand.Text())
		}
		respond(w, map[string]string{"guest_token": token, "studio_name": name, "timezone": zone}, err)
	})
}
