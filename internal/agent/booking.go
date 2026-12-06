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
	StartThread(context.Context, platform.Actor, inventory.StartThread) (inventory.RequestThread, error)
	LeaveRequest(context.Context, platform.Actor, string, string) error
	GuestContext(context.Context, platform.Actor) (GuestContext, error)
	CreateWaitRequest(context.Context, platform.Actor, CreateWaitRequest) (WaitRequest, error)
	UpdateWaitRequest(context.Context, platform.Actor, string, UpdateWaitRequest) (WaitRequest, error)
	SearchAlternatives(context.Context, platform.Actor, SearchAlternatives) ([]Option, error)
	SwitchOffer(context.Context, platform.Actor, SwitchOffer) (inventory.Quote, error)
	LeaveWaitlist(ctx context.Context, actor platform.Actor, commandID string) error
	DeclineOffer(ctx context.Context, actor platform.Actor, offerID, commandID string, version int) error
	IssueDepositInvoice(ctx context.Context, actor platform.Actor, bookingID, commandID string) (checkout.Invoice, error)
	CheckDepositInvoice(ctx context.Context, actor platform.Actor, bookingID string) (checkout.Invoice, error)
}

type GuestContext struct {
	Threads         []inventory.RequestThread `json:"threads,omitempty"`
	OfferStates     []inventory.OfferState    `json:"offer_states,omitempty"`
	AcceptsDeposits bool                      `json:"accepts_deposits"`
	Services        []inventory.Service       `json:"services"`
	Timezone        string                    `json:"timezone"`
	Requests        []WaitRequest             `json:"requests"`
	Offers          []inventory.Quote         `json:"offers"`
}
type Window = inventory.Window
type Preferences = inventory.Preferences
type WaitRequest = inventory.WaitRequest

type CreateWaitRequest struct {
	GuestName   string      `json:"guest_name,omitempty"`
	GuestPhone  string      `json:"guest_phone,omitempty"`
	ThreadID    string      `json:"thread_id,omitempty"`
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
type Option = inventory.Option
type SwitchOffer struct {
	CommandID       string `json:"command_id"`
	OfferID         string `json:"offer_id"`
	ExpectedVersion int    `json:"expected_version"`
	ChosenOption    Option `json:"chosen_option"`
}
