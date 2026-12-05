package main

import (
	"bytes"
	"crypto/subtle"
	"encoding/json"
	"io"
	"log"
	"net/http"
	"os"
	"regexp"
	"strings"
	"time"
)

// Imported original bookings use studio.session_ref.booking_ref.
const bookingRef = `[A-Za-z0-9][A-Za-z0-9_-]{0,63}`

var validBooking = regexp.MustCompile(`^([A-Za-z0-9_-]{1,128}|` + bookingRef + `(\.` + bookingRef + `){2})$`)

func main() {
	token := strings.TrimSpace(os.Getenv("CRM_WEBHOOK_TOKEN"))
	if len(token) < 32 {
		log.Fatal("CRM_WEBHOOK_TOKEN must contain at least 32 characters")
	}
	bookingURL := strings.TrimRight(os.Getenv("BOOKING_URL"), "/")
	if bookingURL == "" {
		bookingURL = "http://127.0.0.1:8081"
	}
	addr := os.Getenv("CRM_WEBHOOK_ADDR")
	if addr == "" {
		addr = "127.0.0.1:8099"
	}
	client := &http.Client{Timeout: 5 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	}}
	studioToken := os.Getenv("CRM_BOOKING_STUDIO_TOKEN")
	if studioToken == "" {
		studioToken = "local-studio"
	}
	server := http.Server{Addr: addr, Handler: webhookHandler(token, bookingURL, studioToken, client), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 10 * time.Second, WriteTimeout: 12 * time.Second}
	log.Fatal(server.ListenAndServe())
}

func webhookHandler(token, bookingURL, studioToken string, client *http.Client) http.Handler {
	expected := []byte("Bearer " + token)
	mux := http.NewServeMux()
	mux.HandleFunc("GET /webhooks/crm/booking-canceled", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		io.WriteString(w, `<!doctype html>
<html lang="ru"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1">
<title>Вебхук отмены записи · FreeSlot</title>
<style>body{font:1rem/1.6 system-ui,sans-serif;margin:3rem auto;padding:0 1rem;max-width:42rem;color:#172823}pre{padding:1rem;background:#edf3f0;overflow:auto}</style>
</head><body><main>
<h1>Вебхук отмены записи</h1>
<p>Адрес отвечает. Чтобы передать отмену, CRM отправляет POST на этот же URL.</p>
<p>Заголовки запроса</p>
<pre>Content-Type: application/json
Authorization: Bearer &lt;токен вебхука&gt;</pre>
<p>Тело запроса</p>
<pre>{"booking_id":"&lt;ID записи в FreeSlot&gt;","command_id":"&lt;ID события отмены&gt;"}</pre>
<p>Повторная доставка должна использовать тот же command_id. Этот локальный адрес доступен только на компьютере, где запущен FreeSlot.</p>
</main></body></html>`)
	})
	mux.HandleFunc("POST /webhooks/crm/booking-canceled", func(w http.ResponseWriter, r *http.Request) {
		if subtle.ConstantTimeCompare([]byte(r.Header.Get("Authorization")), expected) != 1 {
			http.Error(w, "Unauthorized", 401)
			return
		}
		var event struct {
			BookingID string `json:"booking_id"`
			CommandID string `json:"command_id"`
		}
		decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
		if decoder.Decode(&event) != nil || decoder.Decode(new(any)) != io.EOF ||
			!validBooking.MatchString(event.BookingID) || len(event.CommandID) == 0 || len(event.CommandID) > 200 {
			http.Error(w, "Invalid booking_id or command_id", 400)
			return
		}
		body, _ := json.Marshal(map[string]string{"command_id": event.CommandID})
		target := bookingURL + "/studio/bookings/" + event.BookingID + "/cancel"
		upstream, err := http.NewRequestWithContext(r.Context(), http.MethodPost, target, bytes.NewReader(body))
		if err != nil {
			http.Error(w, "Booking unavailable", 502)
			return
		}
		upstream.Header.Set("Authorization", "Bearer "+studioToken)
		upstream.Header.Set("Content-Type", "application/json")
		response, err := client.Do(upstream)
		if err != nil {
			http.Error(w, "Booking unavailable", 502)
			return
		}
		defer response.Body.Close()
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(response.StatusCode)
		io.Copy(w, io.LimitReader(response.Body, 65536))
	})
	return mux
}
