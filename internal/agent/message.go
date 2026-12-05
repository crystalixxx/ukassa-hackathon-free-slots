package agent

import (
	"freeslot.local/app/internal/booking/checkout"
	"freeslot.local/app/internal/booking/inventory"
)

type Msg struct {
	MessageID string            `json:"message_id"`
	Kind      string            `json:"kind"`
	Role      string            `json:"role,omitempty"` // Required for text messages: guest or agent.
	Text      string            `json:"text"`
	Offer     *inventory.Quote  `json:"offer,omitempty"`
	BookingID string            `json:"booking_id,omitempty"`
	Invoice   *checkout.Invoice `json:"invoice,omitempty"`
}
