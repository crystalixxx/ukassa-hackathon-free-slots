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
	booking := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		body, err := io.ReadAll(r.Body)
		if err != nil || r.Method != http.MethodPost || r.URL.Path != "/studio/bookings/seed-1/cancel" ||
			string(body) != `{"command_id":"cancel-1"}` || r.Header.Get("Authorization") != "Bearer local-studio" {
			t.Errorf("unexpected Booking request: %s %s %s (%v)", r.Method, r.URL.Path, body, err)
		}
		io.WriteString(w, `{"ok":true}`)
	}))
	defer booking.Close()
	handler := webhookHandler("test-token", booking.URL, "local-studio", booking.Client())

	for _, entry := range []struct {
		method, token, body string
		status, calls       int
	}{
		{http.MethodGet, "", "", 200, 0},
		{http.MethodPost, "", "", 401, 0},
		{http.MethodPost, "test-token", `{"booking_id":"../seed-1","command_id":"cancel-1"}`, 400, 0},
		{http.MethodPost, "test-token", `{"booking_id":"seed-1","command_id":"cancel-1"}`, 200, 1},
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
	}
}
