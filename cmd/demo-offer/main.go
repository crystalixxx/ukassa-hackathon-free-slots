// demo-offer enqueues the OfferReady example from a fixture array supplied on stdin.
package main

import (
	"encoding/json"
	"log"
	"os"

	outbox "freeslot.local/app/internal/booking/platform"
	"freeslot.local/app/internal/events"
	"freeslot.local/app/internal/platform"
)

func main() {
	var events []events.Event
	if err := json.NewDecoder(os.Stdin).Decode(&events); err != nil {
		log.Fatal(err)
	}
	ctx, stop := platform.Context()
	defer stop()
	db, err := platform.OpenDB(ctx, "booking")
	if err != nil {
		log.Fatal(err)
	}
	defer db.Close()
	for _, e := range events {
		if e.Type != "OfferReady" {
			continue
		}
		tx, err := db.BeginTx(ctx, nil)
		if err != nil {
			log.Fatal(err)
		}
		if err := outbox.Append(ctx, tx, e); err != nil {
			tx.Rollback()
			log.Fatal(err)
		}
		if err := tx.Commit(); err != nil {
			log.Fatal(err)
		}
		log.Printf("demo event %s queued or already present", e.EventID)
		return
	}
	log.Fatal("no OfferReady in input")
}
