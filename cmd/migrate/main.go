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
	for _, service := range []string{"booking", "agent"} {
		db, err := platform.OpenDB(ctx, service)
		if err != nil {
			log.Fatal(err)
		}
		modules := []string{"agent"}
		if service == "booking" {
			modules = []string{"inventory", "checkout"}
		}
		for _, module := range modules {
			if err := migrations.Apply(ctx, db, service, module, migrations.Files); err != nil {
				log.Fatal(err)
			}
		}
		if service == "booking" && *seed {
			if err := migrations.Apply(ctx, db, service, "demo", os.DirFS(".")); err != nil {
				log.Fatal(err)
			}
		}
		db.Close()
	}
	log.Print("migrations applied")
}
