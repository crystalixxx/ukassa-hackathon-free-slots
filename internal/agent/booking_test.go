package agent

import (
	"context"
	"database/sql/driver"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"freeslot.local/app/internal/booking/inventory"
	"freeslot.local/app/internal/platform"
	"github.com/DATA-DOG/go-sqlmock"
)

type guestTools struct {
	BookingTools // This turn only uses GuestContext.
	actor        platform.Actor
	calls        int
}

func (g *guestTools) GuestContext(_ context.Context, a platform.Actor) (GuestContext, error) {
	g.actor = a
	g.calls++
	return GuestContext{Offers: []inventory.Quote{{OfferID: "off-42", Version: 1}}}, nil
}

func TestOffersTurnUsesInjectedBooking(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	mock.ExpectBegin()
	for i := 0; i < 2; i++ {
		mock.ExpectExec("pg_advisory_xact_lock").WillReturnResult(sqlmock.NewResult(0, 1))
		write := mock.ExpectExec("INSERT INTO agent.messages")
		if i == 1 {
			write.WithArgs(platform.DemoActor.StudioID, platform.DemoActor.GuestID, sqlmock.AnyArg(), offerBody("off-42"))
		}
		write.WillReturnResult(sqlmock.NewResult(0, 1))
	}
	mock.ExpectCommit()
	tools := &guestTools{}
	mux := http.NewServeMux()
	Register(mux, db, tools, func(context.Context, string) (platform.Actor, error) { return platform.Actor{}, platform.ErrForbidden })
	req := httptest.NewRequest("POST", "/guest/messages", strings.NewReader(`{"message_id":"m1","text":"/offers"}`))
	req.Header.Set("Authorization", "Bearer "+platform.GuestToken)
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, req)
	if w.Code != 200 || tools.calls != 1 || tools.actor != platform.DemoActor {
		t.Fatalf("status %d, tools %+v: %s", w.Code, tools, w.Body)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

type offerBody string

func (offer offerBody) Match(v driver.Value) bool {
	raw, ok := v.(string)
	if !ok {
		return false
	}
	var msg Msg
	return json.Unmarshal([]byte(raw), &msg) == nil && msg.Kind == "offer" && msg.Offer != nil && msg.Offer.OfferID == string(offer)
}

type transportFunc func(*http.Request) (*http.Response, error)

func (f transportFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestBookingHTTPTools(t *testing.T) {
	actor := platform.Actor{StudioID: "studio-a", GuestID: "guest-a"}
	ctx := context.Background()
	c := BookingClient{BaseURL: "http://booking.invalid/", Token: "service-test"}
	for _, tc := range []struct {
		method, path, body, response string
		call                         func() error
	}{
		{"GET", "/internal/guest-context", "", "{\"timezone\":\"Europe/Moscow\"}", func() error {
			out, e := c.GuestContext(ctx, actor)
			if out.Timezone != "Europe/Moscow" {
				t.Fatal(out)
			}
			return e
		}},
		{"POST", "/internal/wait-requests", `{"command_id":"key","preferences":{"service_id":"s","group_size":2,"budget_total_minor":10,"windows":[]}}`, `{"request_id":"r"}`, func() error {
			_, e := c.CreateWaitRequest(ctx, actor, CreateWaitRequest{CommandID: "key", Preferences: Preferences{ServiceID: "s", GroupSize: 2, BudgetTotalMinor: 10, Windows: []Window{}}})
			return e
		}},
		{"PATCH", "/internal/wait-requests/r%2Fx", `{"command_id":"key","expected_version":2,"preferences":{"service_id":"s","group_size":2,"budget_total_minor":10,"windows":[]},"decline_offer_id":"old"}`, `{"version":3}`, func() error {
			_, e := c.UpdateWaitRequest(ctx, actor, "r/x", UpdateWaitRequest{"key", 2, Preferences{ServiceID: "s", GroupSize: 2, BudgetTotalMinor: 10, Windows: []Window{}}, "old"})
			return e
		}},
		{"POST", "/internal/tools/search_alternatives", `{"offer_id":"o","window":{"weekdays":[6],"earliest_local":"16:00"},"group_size":2}`, `{"options":[{"session_id":"sat"}]}`, func() error {
			out, e := c.SearchAlternatives(ctx, actor, SearchAlternatives{"o", Window{Weekdays: []int{6}, EarliestLocal: "16:00"}, 2})
			if len(out) != 1 || out[0].SessionID != "sat" {
				t.Fatal(out)
			}
			return e
		}},
		{"POST", "/internal/tools/switch_offer", `{"command_id":"k","offer_id":"o","expected_version":1,"chosen_option":{"session_id":"sat","starts_at":"2026-12-12T14:00:00Z","seats":2,"total_minor":540000,"deposit_minor":100000,"currency":"RUB"}}`, `{"offer_id":"new"}`, func() error {
			_, e := c.SwitchOffer(ctx, actor, SwitchOffer{"k", "o", 1, Option{SessionID: "sat", StartsAt: "2026-12-12T14:00:00Z", Seats: 2, TotalMinor: 540000, DepositMinor: 100000, Currency: "RUB"}})
			return e
		}},
		{"POST", "/internal/offers/o%2Fx/decline", `{"command_id":"k","expected_version":2}`, `{"ok":true}`, func() error { return c.DeclineOffer(ctx, actor, "o/x", "k", 2) }},
		{"POST", "/internal/tools/issue_deposit_invoice", `{"booking_id":"b","command_id":"k"}`, `{"state":"PENDING"}`, func() error { _, e := c.IssueDepositInvoice(ctx, actor, "b", "k"); return e }},
		{"POST", "/internal/tools/check_deposit_invoice", `{"booking_id":"b"}`, `{"state":"PAID"}`, func() error {
			out, e := c.CheckDepositInvoice(ctx, actor, "b")
			if out.State != "PAID" {
				t.Fatal(out)
			}
			return e
		}},
	} {
		t.Run(tc.method+" "+tc.path, func(t *testing.T) {
			c.HTTP = &http.Client{Transport: transportFunc(func(r *http.Request) (*http.Response, error) {
				if r.Method != tc.method || r.URL.EscapedPath() != tc.path || r.Header.Get("Authorization") != "Bearer service-test" || r.Header.Get("X-Studio-ID") != actor.StudioID || r.Header.Get("X-Guest-ID") != actor.GuestID {
					t.Fatalf("unexpected request %v", r)
				}
				if tc.body != "" {
					var want, got any
					if err := json.Unmarshal([]byte(tc.body), &want); err != nil {
						t.Fatal(err)
					}
					if err := json.NewDecoder(r.Body).Decode(&got); err != nil || !reflect.DeepEqual(got, want) {
						t.Fatalf("body %v, want %v", got, want)
					}
				}
				return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(tc.response))}, nil
			})}
			if err := tc.call(); err != nil {
				t.Fatal(err)
			}
		})
	}
	c.HTTP = &http.Client{Transport: transportFunc(func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 409, Body: io.NopCloser(strings.NewReader(`{"code":"stale_version","message":"changed"}`))}, nil
	})}
	_, err := c.SwitchOffer(ctx, actor, SwitchOffer{})
	var failure *BookingError
	if !errors.As(err, &failure) || failure.Status != 409 || failure.Code != "stale_version" {
		t.Fatalf("lost Booking error: %v", err)
	}
}
