package events

import "encoding/json"

type Event struct {
	EventID     string          `json:"event_id"`
	Type        string          `json:"type"`
	StudioID    string          `json:"studio_id"`
	GuestID     string          `json:"guest_id"`
	AggregateID string          `json:"aggregate_id"`
	Version     int             `json:"version"`
	Payload     json.RawMessage `json:"payload"`
}
