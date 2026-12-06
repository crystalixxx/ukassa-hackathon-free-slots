package main

import (
	"flag"
	"log"
	"os"

	"freeslot.local/app/internal/platform"
	"freeslot.local/app/migrations"
)

func main() {
	seed := flag.Bool("demo", false, "load the local studio demo data")
	flag.Parse()
	ctx, stop := platform.Context()
	defer stop()
	booking, err := platform.OpenDB(ctx, "booking")
	if err != nil {
		log.Fatal(err)
	}
	defer booking.Close()
	for _, module := range []string{"inventory", "checkout"} {
		if err := migrations.Apply(ctx, booking, "booking", module, migrations.Files); err != nil {
			log.Fatal(err)
		}
	}
	if *seed {
		if err := migrations.Apply(ctx, booking, "booking", "demo", os.DirFS(".")); err != nil {
			log.Fatal(err)
		}
	}
	agent, err := platform.OpenDB(ctx, "agent")
	if err != nil {
		log.Fatal(err)
	}
	defer agent.Close()
	if err := migrations.Apply(ctx, agent, "agent", "agent", migrations.Files); err != nil {
		log.Fatal(err)
	}
	if err := migrations.BackfillWaitRequestContacts(ctx, booking, agent); err != nil {
		log.Fatal(err)
	}
	log.Print("migrations applied")
}
