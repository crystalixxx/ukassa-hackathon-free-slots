package inventory_test

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"net/http/httptest"
	"testing"

	"freeslot.local/app/internal/platform"
)

func TestPublicStudioEntry(t *testing.T) {
	f := newFixture(t)
	first := f.actor.StudioID
	second := first + "-empty"
	f.exec("INSERT INTO booking.inventory_studios(id,timezone) VALUES($1,'Europe/Moscow')", second)
	t.Cleanup(func() {
		f.exec("DELETE FROM booking.access_sessions WHERE studio_id IN ($1,$2)", first, second)
		f.exec("DELETE FROM booking.inventory_studios WHERE id=$1", second)
	})
	request := func(method, path, token string, body map[string]string) *httptest.ResponseRecorder {
		raw, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		r := httptest.NewRequest(method, path, bytes.NewReader(raw))
		if token != "" {
			r.Header.Set("Authorization", "Bearer "+token)
		}
		w := httptest.NewRecorder()
		f.mux.ServeHTTP(w, r)
		return w
	}
	open := func(studio, key string) string {
		t.Helper()
		w := request("POST", "/public/studios/"+studio+"/session", "", map[string]string{"browser_key": key})
		var out struct {
			Token string `json:"guest_token"`
		}
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &out) != nil || len(out.Token) != 64 || w.Header().Get("Cache-Control") != "no-store" {
			t.Fatalf("public session HTTP %d", w.Code)
		}
		return out.Token
	}
	makeKey := func() string { var key [32]byte; rand.Read(key[:]); return hex.EncodeToString(key[:]) }
	key := makeKey()
	a, b, other := open(first, key), open(first, makeKey()), open(second, key)
	if a != open(first, key) || a == b || a == other {
		t.Fatal("unstable or shared visitor credentials")
	}
	actor := func(token string) platform.Actor {
		t.Helper()
		w := request("GET", "/guest/session", token, nil)
		var out platform.Actor
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &out) != nil || out.GuestID == "" {
			t.Fatal("invalid guest")
		}
		return out
	}
	if actor(a).GuestID == actor(b).GuestID || actor(a).StudioID != first || actor(other).StudioID != second {
		t.Fatal("visitor identity not isolated")
	}
	if w := request("GET", "/studio/onboarding", a, nil); w.Code != 403 {
		t.Fatalf("guest entered private cabinet: %d", w.Code)
	}
	if w := request("POST", "/public/studios/missing-"+first+"/session", "", map[string]string{"browser_key": key}); w.Code != 404 {
		t.Fatal(w.Code)
	}
	if w := request("POST", "/public/studios/"+first+"/session", "", map[string]string{"browser_key": key, "guest_id": "someone"}); w.Code != 400 {
		t.Fatal(w.Code)
	}
}
