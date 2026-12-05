package agent

import (
	"context"

	"freeslot.local/app/internal/booking/checkout"
	"freeslot.local/app/internal/booking/inventory"
	"freeslot.local/app/internal/platform"
)

// BookingTools is the service boundary available to an Agent turn.
// The actor is supplied by the session or event handler, not by the model.
type BookingTools interface {
	GuestContext(context.Context, platform.Actor) (GuestContext, error)
	CreateWaitRequest(context.Context, platform.Actor, CreateWaitRequest) (WaitRequest, error)
	UpdateWaitRequest(context.Context, platform.Actor, string, UpdateWaitRequest) (WaitRequest, error)
	SearchAlternatives(context.Context, platform.Actor, SearchAlternatives) ([]Option, error)
	SwitchOffer(context.Context, platform.Actor, SwitchOffer) (inventory.Quote, error)
	IssueDepositInvoice(ctx context.Context, actor platform.Actor, bookingID, commandID string) (checkout.Invoice, error)
	CheckDepositInvoice(ctx context.Context, actor platform.Actor, bookingID string) (checkout.Invoice, error)
}

type GuestContext struct {
	Timezone string            `json:"timezone"`
	Requests []WaitRequest     `json:"requests"`
	Offers   []inventory.Quote `json:"offers"`
}
type Window struct {
	Weekdays      []int  `json:"weekdays"`
	EarliestLocal string `json:"earliest_local"`
}
type Preferences struct {
	ServiceID        string   `json:"service_id"`
	GroupSize        int      `json:"group_size"`
	BudgetTotalMinor int64    `json:"budget_total_minor"`
	Windows          []Window `json:"windows"`
}
type WaitRequest struct {
	RequestID   string      `json:"request_id"`
	Version     int         `json:"version"`
	Preferences Preferences `json:"preferences"`
}
type CreateWaitRequest struct {
	CommandID   string      `json:"command_id"`
	Preferences Preferences `json:"preferences"`
}
type UpdateWaitRequest struct {
	CommandID       string      `json:"command_id"`
	ExpectedVersion int         `json:"expected_version"`
	Preferences     Preferences `json:"preferences"`
	DeclineOfferID  string      `json:"decline_offer_id,omitempty"`
}
type SearchAlternatives struct {
	OfferID   string `json:"offer_id"`
	Window    Window `json:"window"`
	GroupSize int    `json:"group_size"`
}
type Option struct {
	SessionID    string `json:"session_id"`
	StartsAt     string `json:"starts_at"`
	Seats        int    `json:"seats"`
	TotalMinor   int64  `json:"total_minor"`
	DepositMinor int64  `json:"deposit_minor"`
	Currency     string `json:"currency"`
}
type SwitchOffer struct {
	CommandID       string `json:"command_id"`
	OfferID         string `json:"offer_id"`
	ExpectedVersion int    `json:"expected_version"`
	ChosenOption    Option `json:"chosen_option"`
}
