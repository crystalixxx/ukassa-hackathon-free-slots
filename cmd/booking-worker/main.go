package main

import (
	"log"
	"net/http"
	"time"

	"freeslot.local/app/internal/booking/checkout"
	"freeslot.local/app/internal/booking/inventory"
	"freeslot.local/app/internal/booking/worker"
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
	w := worker.Outbox{DB: db, Client: &http.Client{Timeout: 5 * time.Second}, Endpoint: platform.Env("AGENT_URL", "http://127.0.0.1:8082") + "/internal/events", Token: platform.ServiceToken()}
	go w.Run(ctx)
	inv := &inventory.Inventory{DB: db}
	orders := checkout.New(db, inv)
	if err := orders.EnablePayments(); err != nil {
		log.Fatal(err)
	}
	inv.AcceptsDeposits = orders.AcceptsDeposits
	go orders.RunPayments(ctx)
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	reconcile := true
	for {
		if reconcile {
			if err := inv.ReconcileWaiting(ctx); err != nil {
				log.Printf("resume waiting requests: %v", err)
			} else {
				reconcile = false
			}
		}
		if err := inv.RefreshDue(ctx); err != nil && ctx.Err() == nil {
			log.Printf("refresh offers: %v", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}
