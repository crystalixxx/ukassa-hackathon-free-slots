package agent

import (
	"encoding/json"
	"os"
	"testing"

	"freeslot.local/app/internal/events"
)

func TestEventMessages(t *testing.T) {
	data, err := os.ReadFile("../../demo/fixtures/events.json")
	if err != nil {
		t.Fatal(err)
	}
	var events []events.Event
	if err := json.Unmarshal(data, &events); err != nil {
		t.Fatal(err)
	}
	kinds := map[string]string{"OfferReady": "offer", "CheckoutAuthorized": "text", "InvoiceReady": "invoice", "BookingConfirmed": "confirmation"}
	for _, event := range events {
		t.Run(event.Type, func(t *testing.T) {
			msg, err := eventMessage(event)
			if err != nil {
				t.Fatal(err)
			}
			if msg.Kind != kinds[event.Type] || msg.MessageID == "" {
				t.Fatalf("unexpected message: %+v", msg)
			}
			if event.Type == "OfferReady" {
				if msg.Offer == nil || msg.Offer.OfferID != event.AggregateID {
					t.Fatal("missing offer for checkout card")
				}
			} else if msg.BookingID != event.AggregateID {
				t.Fatal("missing booking for restoring the card")
			}
			if event.Type == "InvoiceReady" && (msg.Invoice == nil || msg.Invoice.URL == "") {
				t.Fatal("missing invoice link")
			}
			event.AggregateID = "another-aggregate"
			if _, err := eventMessage(event); err == nil {
				t.Fatal("accepted payload for a different aggregate")
			}
		})
	}
}
