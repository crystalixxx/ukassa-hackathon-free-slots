package contracts

import (
	"encoding/json"
	"time"
)

type Quote struct {
	OfferID      string    `json:"offer_id"`
	Version      int       `json:"version"`
	Activity     string    `json:"activity"`
	StartsAt     time.Time `json:"starts_at"`
	PartySize    int       `json:"party_size"`
	TotalMinor   int64     `json:"total_minor"`
	DepositMinor int64     `json:"deposit_minor"`
	Currency     string    `json:"currency"`
	ExpiresAt    time.Time `json:"expires_at"`
}

type AcceptOffer struct {
	Version   int    `json:"version"`
	CommandID string `json:"command_id"`
}

type Booking struct {
	ID            string    `json:"booking_id"`
	Status        string    `json:"status"`
	InvoiceStatus string    `json:"invoice_status,omitempty"`
	InvoiceID     string    `json:"invoice_id,omitempty"`
	PaymentURL    string    `json:"payment_url,omitempty"`
	Reason        string    `json:"reason,omitempty"`
	HoldUntil     time.Time `json:"hold_until"`
	Quote         Quote     `json:"quote"`
}

type Event struct {
	ID          string          `json:"event_id"`
	Type        string          `json:"type"`
	StudioID    string          `json:"studio_id"`
	GuestID     string          `json:"guest_id"`
	AggregateID string          `json:"aggregate_id"`
	Version     int             `json:"version"`
	Payload     json.RawMessage `json:"payload"`
}

type Error struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}
