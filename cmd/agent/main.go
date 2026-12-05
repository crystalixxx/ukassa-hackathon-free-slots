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
	var model *agent.Model
	if key := platform.Env("LLM_API_KEY", ""); key != "" {
		model = &agent.Model{
			APIKey:  key,
			BaseURL: platform.Env("LLM_BASE_URL", "https://api.aitunnel.ru/v1"),
			Name:    platform.Env("LLM_MODEL", "deepseek-v4.1-flash-1017"),
			HTTP:    &http.Client{Timeout: 35 * time.Second},
		}
	}
	agent.Register(mux, db, booking, booking.GuestSession, model)
	if err := platform.ServeWithWriteTimeout(ctx, platform.Env("AGENT_ADDR", "127.0.0.1:8082"), mux, 55*time.Second); err != nil {
		log.Fatal(err)
	}
}
