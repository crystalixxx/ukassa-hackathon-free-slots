package main

import (
	"log"

	"freeslot.local/app/internal/booking/checkout"
	"freeslot.local/app/internal/booking/inventory"
	"freeslot.local/app/internal/booking/studio"
	"freeslot.local/app/internal/platform"
)

func main() {
	ctx, stop := platform.Context()
	defer stop()
	db, err := platform.OpenDB(ctx, "booking")
	if err != nil {
		log.Fatal(err)
	}
	defer db.Close()
	mux := platform.Mux(db)
	if platform.Env("METRICS_ENABLED", "false") == "true" {
		mux.HandleFunc("GET /metrics/business", platform.Metrics(db, true))
	}
	inv := &inventory.Inventory{DB: db}
	orders := checkout.New(db, inv)
	if err := orders.EnablePayments(); err != nil {
		log.Fatal(err)
	}
	inv.AcceptsDeposits = orders.AcceptsDeposits
	inv.Register(mux)
	orders.Register(mux)
	studio.Register(mux, inv, orders, platform.DatabaseSessions(db, platform.StudioRole))
	if err := platform.Serve(ctx, platform.Env("BOOKING_ADDR", "127.0.0.1:8081"), mux); err != nil {
		log.Fatal(err)
	}
}
