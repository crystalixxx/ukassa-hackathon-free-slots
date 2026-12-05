package demo_test

import (
	"encoding/json"
	"os"
	"testing"

	"freeslot.local/app/internal/booking/inventory"
	"freeslot.local/app/internal/events"
)

func TestFixtureScenarios(t *testing.T) {
	files := map[string]int64{
		"fixtures/saturday_acceptable.json":  540000,
		"fixtures/saturday_over_budget.json": 580000,
	}
	for file, wantTotal := range files {
		t.Run(file, func(t *testing.T) {
			data, err := os.ReadFile(file)
			if err != nil {
				t.Fatal(err)
			}
			var scenario struct {
				Friday   inventory.Quote `json:"friday_offer"`
				Saturday struct {
					Seats int   `json:"seats"`
					Total int64 `json:"total_minor"`
				} `json:"saturday_option"`
				Budget int64  `json:"budget_minor"`
				Action string `json:"expected_action"`
			}
			if err := json.Unmarshal(data, &scenario); err != nil {
				t.Fatal(err)
			}
			q := scenario.Friday
			if q.Seats != 2 || q.TotalMinor != 500000 || q.DepositMinor != 100000 || q.Currency != "RUB" || scenario.Budget != 550000 {
				t.Fatalf("unexpected Friday offer or budget: %+v, %d", q, scenario.Budget)
			}
			if scenario.Saturday.Seats != q.Seats || scenario.Saturday.Total != wantTotal {
				t.Fatalf("unexpected Saturday option: %+v", scenario.Saturday)
			}
			wantAction := "keep_friday_and_ask"
			if scenario.Saturday.Total <= scenario.Budget {
				wantAction = "offer_saturday_and_ask"
			}
			if scenario.Action != wantAction {
				t.Fatalf("expected_action = %q, want %q", scenario.Action, wantAction)
			}
		})
	}
}

func TestEventExamples(t *testing.T) {
	data, err := os.ReadFile("fixtures/events.json")
	if err != nil {
		t.Fatal(err)
	}
	var events []events.Event
	if err := json.Unmarshal(data, &events); err != nil {
		t.Fatal(err)
	}
	wantTypes := []string{"OfferReady", "CheckoutAuthorized", "InvoiceReady", "BookingConfirmed"}
	if len(events) != len(wantTypes) {
		t.Fatalf("got %d events", len(events))
	}
	seen := make(map[string]bool)
	for i, event := range events {
		if event.Type != wantTypes[i] || event.Version < 1 || event.StudioID == "" || event.GuestID == "" || event.AggregateID == "" || event.EventID == "" || seen[event.EventID] || !json.Valid(event.Payload) {
			t.Fatalf("invalid event %d: %+v", i, event)
		}
		seen[event.EventID] = true
	}
}
