package main

import (
	"log"
	"net/http"
	"time"

	"freeslot.local/app/internal/agent"
	"freeslot.local/app/internal/platform"
)

func main() {
	ctx, stop := platform.Context()
	defer stop()
	db, err := platform.OpenDB(ctx, "agent")
	if err != nil {
		log.Fatal(err)
	}
	defer db.Close()
	mux := platform.Mux(db)
	booking := agent.BookingClient{BaseURL: platform.Env("BOOKING_URL", "http://127.0.0.1:8081"), Token: platform.ServiceToken(), HTTP: &http.Client{Timeout: 5 * time.Second}}
	agent.Register(mux, db, booking, booking.GuestSession)
	if err := platform.Serve(ctx, platform.Env("AGENT_ADDR", "127.0.0.1:8082"), mux); err != nil {
		log.Fatal(err)
	}
}
