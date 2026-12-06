package agent

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"freeslot.local/app/internal/booking/checkout"
	"freeslot.local/app/internal/booking/inventory"
	"freeslot.local/app/internal/platform"
)

type BookingClient struct {
	BaseURL, Token string
	HTTP           *http.Client
}
type BookingError struct {
	Status  int    `json:"-"`
	Code    string `json:"code"`
	Message string `json:"message"`
}

func (e *BookingError) Error() string {
	return fmt.Sprintf("Booking HTTP %d (%s): %s", e.Status, e.Code, e.Message)
}

func (c BookingClient) call(ctx context.Context, actor platform.Actor, method, path string, input, output any) error {
	var body bytes.Buffer
	if input != nil {
		if err := json.NewEncoder(&body).Encode(input); err != nil {
			return err
		}
	}
	req, err := http.NewRequestWithContext(ctx, method, strings.TrimRight(c.BaseURL, "/")+path, &body)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+c.Token)
	req.Header.Set("X-Studio-ID", actor.StudioID)
	req.Header.Set("X-Guest-ID", actor.GuestID)
	if input != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	res, err := c.HTTP.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		failure := &BookingError{Status: res.StatusCode}
		if err := json.NewDecoder(res.Body).Decode(failure); err != nil {
			return fmt.Errorf("Booking HTTP %d: %w", res.StatusCode, err)
		}
		return failure
	}
	return json.NewDecoder(res.Body).Decode(output)
}
func (c BookingClient) GuestContext(ctx context.Context, actor platform.Actor) (GuestContext, error) {
	var out GuestContext
	err := c.call(ctx, actor, http.MethodGet, "/internal/guest-context", nil, &out)
	return out, err
}
func (c BookingClient) CreateWaitRequest(ctx context.Context, actor platform.Actor, input CreateWaitRequest) (WaitRequest, error) {
	var out WaitRequest
	err := c.call(ctx, actor, http.MethodPost, "/internal/wait-requests", input, &out)
	return out, err
}
func (c BookingClient) UpdateWaitRequest(ctx context.Context, actor platform.Actor, id string, input UpdateWaitRequest) (WaitRequest, error) {
	var out WaitRequest
	err := c.call(ctx, actor, http.MethodPatch, "/internal/wait-requests/"+url.PathEscape(id), input, &out)
	return out, err
}
func (c BookingClient) SearchAlternatives(ctx context.Context, actor platform.Actor, input SearchAlternatives) ([]Option, error) {
	var out struct {
		Options []Option `json:"options"`
	}
	err := c.call(ctx, actor, http.MethodPost, "/internal/tools/search_alternatives", input, &out)
	return out.Options, err
}
func (c BookingClient) SwitchOffer(ctx context.Context, actor platform.Actor, input SwitchOffer) (inventory.Quote, error) {
	var out inventory.Quote
	err := c.call(ctx, actor, http.MethodPost, "/internal/tools/switch_offer", input, &out)
	return out, err
}
func (c BookingClient) LeaveWaitlist(ctx context.Context, actor platform.Actor, commandID string) error {
	var out struct{ OK bool }
	err := c.call(ctx, actor, http.MethodPost, "/internal/waitlist/leave", map[string]string{"command_id": commandID}, &out)
	if err == nil && !out.OK {
		return fmt.Errorf("Booking did not confirm leaving the waitlist")
	}
	return err
}

func (c BookingClient) DeclineOffer(ctx context.Context, actor platform.Actor, offerID, commandID string, version int) error {
	var out struct{ OK bool }
	err := c.call(ctx, actor, http.MethodPost, "/internal/offers/"+url.PathEscape(offerID)+"/decline",
		map[string]any{"command_id": commandID, "expected_version": version}, &out)
	if err == nil && !out.OK {
		return fmt.Errorf("Booking did not confirm the decline")
	}
	return err
}
func (c BookingClient) IssueDepositInvoice(ctx context.Context, actor platform.Actor, bookingID, commandID string) (checkout.Invoice, error) {
	var out checkout.Invoice
	err := c.call(ctx, actor, http.MethodPost, "/internal/tools/issue_deposit_invoice", map[string]string{"booking_id": bookingID, "command_id": commandID}, &out)
	return out, err
}
func (c BookingClient) CheckDepositInvoice(ctx context.Context, actor platform.Actor, bookingID string) (checkout.Invoice, error) {
	var out checkout.Invoice
	err := c.call(ctx, actor, http.MethodPost, "/internal/tools/check_deposit_invoice", map[string]string{"booking_id": bookingID}, &out)
	return out, err
}

// GuestSession authenticates the incoming guest with Booking before reading or
// writing the Agent history. The caller cannot select its studio using headers.
func (c BookingClient) GuestSession(ctx context.Context, token string) (platform.Actor, error) {
	var actor platform.Actor
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(c.BaseURL, "/")+"/guest/session", nil)
	if err != nil {
		return actor, err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	res, err := c.HTTP.Do(req)
	if err != nil {
		return actor, err
	}
	defer res.Body.Close()
	if res.StatusCode == http.StatusForbidden {
		return actor, platform.ErrForbidden
	}
	if res.StatusCode != http.StatusOK {
		return actor, fmt.Errorf("guest session: HTTP %d", res.StatusCode)
	}
	if err := json.NewDecoder(res.Body).Decode(&actor); err != nil {
		return actor, err
	}
	if actor.StudioID == "" || actor.GuestID == "" {
		return actor, fmt.Errorf("incomplete guest session")
	}
	return actor, nil
}

func (c BookingClient) StartThread(ctx context.Context, a platform.Actor, in inventory.StartThread) (inventory.RequestThread, error) {
	var out inventory.RequestThread
	err := c.call(ctx, a, http.MethodPost, "/internal/request-threads", in, &out)
	return out, err
}

func (c BookingClient) LeaveRequest(ctx context.Context, a platform.Actor, requestID, command string) error {
	var out struct{ OK bool }
	return c.call(ctx, a, http.MethodPost, "/internal/waitlist/leave", map[string]string{"command_id": command, "request_id": requestID}, &out)
}
