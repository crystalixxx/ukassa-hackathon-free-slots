package agent

import (
	"freeslot.local/app/internal/booking/checkout"
	"freeslot.local/app/internal/booking/inventory"
)

type Msg struct {
	Choice             string            `json:"choice,omitempty"`
	InReplyTo          string            `json:"in_reply_to,omitempty"`
	RequestID          string            `json:"request_id,omitempty"`
	SuggestedServiceID string            `json:"suggested_service_id,omitempty"`
	TargetRequestID    string            `json:"target_request_id,omitempty"`
	MessageID          string            `json:"message_id"`
	Kind               string            `json:"kind"`
	Role               string            `json:"role,omitempty"` // Required for text messages: guest or agent.
	Text               string            `json:"text"`
	Offer              *inventory.Quote  `json:"offer,omitempty"`
	BookingID          string            `json:"booking_id,omitempty"`
	Invoice            *checkout.Invoice `json:"invoice,omitempty"`
}
