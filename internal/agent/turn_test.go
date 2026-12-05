package agent

import (
	"context"
	"strings"
	"testing"

	"freeslot.local/app/internal/booking/inventory"
	"freeslot.local/app/internal/platform"
)

type turnTools struct {
	BookingTools
	created      CreateWaitRequest
	alternatives []Option
	search       SearchAlternatives
}

func (f *turnTools) CreateWaitRequest(_ context.Context, _ platform.Actor, request CreateWaitRequest) (WaitRequest, error) {
	f.created = request
	return WaitRequest{RequestID: "request-1"}, nil
}

func (f *turnTools) SearchAlternatives(_ context.Context, _ platform.Actor, input SearchAlternatives) ([]Option, error) {
	f.search = input
	return f.alternatives, nil
}

func TestTurnKeepsDraftWhileClarifyingBudget(t *testing.T) {
	tools := &turnTools{}
	h := chat{tools: tools}
	guest := GuestContext{Services: []inventory.Service{{ServiceID: "wheel"}}}
	var state turnState
	reply, err := h.execute(context.Background(), platform.Actor{}, "first", decision{
		Action: "draft", Patch: draft{ServiceID: "wheel", GroupSize: 2, BudgetMinor: 300000,
			Windows: []Window{{Weekdays: []int{5}, EarliestLocal: "19:00"}}},
	}, guest, &state, "")
	if err != nil || state.Awaiting != "budget_scope" || tools.created.CommandID != "" ||
		!strings.Contains(reply.Text, "бюджет") {
		t.Fatalf("first turn: %+v, %+v, %v", reply, state, err)
	}
	_, err = h.execute(context.Background(), platform.Actor{}, "second", decision{
		Action: "draft", Patch: draft{BudgetScope: "per_person"},
	}, guest, &state, "")
	p := tools.created.Preferences
	if err != nil || state.RequestID != "request-1" || p.BudgetTotalMinor != 600000 ||
		p.ServiceID != "wheel" || p.GroupSize != 2 || len(p.Windows) != 1 {
		t.Fatalf("saved preferences: %+v, %+v, %v", p, state, err)
	}
}

func TestSearchFiltersPriceWithoutReplacingOffer(t *testing.T) {
	for _, price := range []int64{540000, 580000} {
		tools := &turnTools{alternatives: []Option{{SessionID: "sat", Seats: 2, TotalMinor: price}}}
		h := chat{tools: tools}
		guest := GuestContext{Offers: []inventory.Quote{{OfferID: "friday", Seats: 2}}}
		var state turnState
		reply, err := h.execute(context.Background(), platform.Actor{}, "search", decision{
			Action: "search", BudgetTotalMinor: 550000,
			Window: Window{Weekdays: []int{6}, EarliestLocal: "16:00"},
		}, guest, &state, "")
		if err != nil || tools.search.OfferID != "friday" || state.Offer.OfferID != "friday" ||
			(len(state.Options) == 1) != (price == 540000) ||
			!strings.Contains(reply.Text, "Первоначальное предложение действует") {
			t.Fatalf("price %d: %+v, %+v, %v", price, reply, state, err)
		}
	}
}
