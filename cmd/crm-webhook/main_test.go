package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

func TestWebhookRoutes(t *testing.T) {
	const route = "/webhooks/crm/booking-canceled"
	var calls atomic.Int32
	ref := strings.Repeat("a", 64)
	imported := strings.Join([]string{ref, ref, ref}, ".")
	paths := make(chan string, 1)
	booking := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		paths <- r.URL.Path
		body, err := io.ReadAll(r.Body)
		if err != nil || r.Method != http.MethodPost ||
			string(body) != `{"command_id":"cancel-1"}` || r.Header.Get("Authorization") != "Bearer local-studio" {
			t.Errorf("unexpected Booking request: %s %s %s (%v)", r.Method, r.URL.Path, body, err)
		}
		io.WriteString(w, `{"ok":true}`)
	}))
	defer booking.Close()
	handler := webhookHandler("test-token", booking.URL, "local-studio", booking.Client())

	for _, entry := range []struct {
		method, token, body, bookingID string
		status, calls                  int
	}{
		{http.MethodGet, "", "", "", 200, 0},
		{http.MethodPost, "", "", "", 401, 0},
		{http.MethodPost, "test-token", `{"booking_id":"../seed-1","command_id":"cancel-1"}`, "", 400, 0},
		{http.MethodPost, "test-token", `{"booking_id":"seed-1","command_id":"cancel-1"}`, "seed-1", 200, 1},
		{http.MethodPost, "test-token", `{"booking_id":"` + imported + `","command_id":"cancel-1"}`, imported, 200, 2},
	} {
		req := httptest.NewRequest(entry.method, route, strings.NewReader(entry.body))
		if entry.token != "" {
			req.Header.Set("Authorization", "Bearer "+entry.token)
		}
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != entry.status || int(calls.Load()) != entry.calls {
			t.Fatalf("%s returned %d and %d upstream calls; want %d and %d", entry.method, rec.Code, calls.Load(), entry.status, entry.calls)
		}
		if entry.bookingID != "" {
			if got := <-paths; got != "/studio/bookings/"+entry.bookingID+"/cancel" {
				t.Fatalf("wrong Booking path: %s", got)
			}
		}
	}
}
