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
	declined     string
}

func (f *turnTools) DeclineOffer(_ context.Context, _ platform.Actor, id, key string, version int) error {
	if key != "msg" || version != 2 {
		panic("decline used the wrong command or version")
	}
	f.declined = id
	return nil
}

func TestDeclineOnlyChangesTheSelectedOffer(t *testing.T) {
	tools := &turnTools{}
	h := chat{tools: tools}
	quote := inventory.Quote{OfferID: "friday", Version: 2}
	guest := GuestContext{Offers: []inventory.Quote{quote}}
	state := turnState{RequestID: "r", Offer: &quote, Options: []Option{{SessionID: "sat"}}}
	for _, invalid := range []string{"", "old"} {
		_, err := h.execute(t.Context(), platform.Actor{}, "msg", decision{Action: "decline", OfferID: invalid}, guest, &state, "", "")
		if err != nil || tools.declined != "" || state.Offer == nil {
			t.Fatal("declined a missing or stale reference")
		}
	}
	_, err := h.execute(t.Context(), platform.Actor{}, "msg", decision{Action: "decline", OfferID: "friday"}, guest, &state, "", "")
	if err != nil || tools.declined != "friday" || state.RequestID != "r" || state.Offer != nil || len(state.Options) != 0 {
		t.Fatalf("decline result: %+v, %v", state, err)
	}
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
	}, guest, &state, "", "")
	if err != nil || state.Awaiting != "budget_scope" || tools.created.CommandID != "" ||
		!strings.Contains(reply.Text, "бюджет") {
		t.Fatalf("first turn: %+v, %+v, %v", reply, state, err)
	}
	reply, err = h.execute(context.Background(), platform.Actor{}, "second", decision{
		Action: "draft", Patch: draft{BudgetScope: "per_person"},
	}, guest, &state, "", "")
	p := tools.created.Preferences
	if err != nil || !strings.Contains(reply.Text, "без предоплаты") || state.RequestID != "request-1" || p.BudgetTotalMinor != 600000 ||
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
		}, guest, &state, "", "")
		if err != nil || tools.search.OfferID != "friday" || state.Offer.OfferID != "friday" ||
			(len(state.Options) == 1) != (price == 540000) ||
			!strings.Contains(reply.Text, "Первоначальное предложение действует") {
			t.Fatalf("price %d: %+v, %+v, %v", price, reply, state, err)
		}
	}
}

func TestReturningGuestStartsFreshDraft(t *testing.T) {
	tools := &turnTools{}
	h := chat{tools: tools}
	previous := turnState{
		RequestID: "previous", Draft: draft{ServiceID: "wheel", GroupSize: 2, BudgetMinor: 600000, BudgetScope: "total"},
	}
	if previous.editableDraft([]WaitRequest{{RequestID: "previous"}}).RequestID != "previous" {
		t.Fatal("lost an editable request")
	}
	guest := GuestContext{Services: []inventory.Service{{ServiceID: "wheel"}}}
	state := previous.editableDraft(guest.Requests)
	_, err := h.execute(t.Context(), platform.Actor{}, "next", decision{Action: "draft", Patch: draft{
		ServiceID: "wheel", GroupSize: 3, Windows: []Window{{Weekdays: []int{5}, EarliestLocal: "19:00"}},
	}}, guest, &state, "", "")
	if err != nil || state.Awaiting != "budget_minor" || tools.created.CommandID != "" {
		t.Fatalf("new booking inherited old terms: %+v, %v", state, err)
	}
	_, err = h.execute(t.Context(), platform.Actor{}, "budget", decision{Action: "draft",
		Patch: draft{BudgetMinor: 900000, BudgetScope: "total"}}, guest, &state, "", "")
	if err != nil || tools.created.CommandID != "budget" || tools.created.Preferences.GroupSize != 3 {
		t.Fatalf("new request not created: %+v, %v", tools.created, err)
	}
}

type lostChoiceTools struct{ BookingTools }

func (lostChoiceTools) SwitchOffer(context.Context, platform.Actor, SwitchOffer) (inventory.Quote, error) {
	return inventory.Quote{}, &BookingError{Status: 409, Code: "places_unavailable"}
}

func TestLostAlternativeBecomesConversationReply(t *testing.T) {
	h := chat{tools: lostChoiceTools{}}
	q := inventory.Quote{OfferID: "old", Version: 1}
	state := turnState{Offer: &q, Options: []Option{{SessionID: "sat", Seats: 2}}}
	reply, err := h.execute(t.Context(), platform.Actor{}, "choice", decision{Action: "switch", Option: 1}, GuestContext{Offers: []inventory.Quote{q}}, &state, "", "")
	if err != nil || !strings.Contains(reply.Text, "уже недоступен") || state.Options != nil {
		t.Fatalf("lost choice: %+v %v", reply, err)
	}
}

func TestDraftUsesLatestFormPreferences(t *testing.T) {
	req := WaitRequest{RequestID: "r", Version: 3, Preferences: Preferences{GroupSize: 2, BudgetTotalMinor: 6000}}
	for _, initial := range []turnState{{}, {RequestID: "r", RequestVersion: 2, Draft: draft{GroupSize: 10}}} {
		next := initial.editableDraft([]WaitRequest{req})
		if next.RequestID != "r" || next.RequestVersion != 3 || next.Draft.GroupSize != 2 || next.Draft.BudgetScope != "total" {
			t.Fatal(next)
		}
	}
}

func TestThreadScopeAndUnlimitedPrice(t *testing.T) {
	g := GuestContext{
		Requests:    []WaitRequest{{RequestID: "wheel"}, {RequestID: "jump"}},
		Offers:      []inventory.Quote{{OfferID: "old"}, {OfferID: "new"}},
		OfferStates: []inventory.OfferState{{RequestID: "wheel", OfferID: "old", BookingID: "first"}, {RequestID: "jump", OfferID: "new", BookingID: "second"}},
	}
	jump, offers, bookings := g.forThread("jump")
	if len(jump.Requests) != 1 || jump.Requests[0].RequestID != "jump" || len(jump.Offers) != 1 || jump.Offers[0].OfferID != "new" || len(offers) != 1 || len(bookings) != 1 || bookings[0] != "second" {
		t.Fatal(jump, offers, bookings)
	}
	tools := &turnTools{}
	h := chat{tools: tools}
	state := turnState{Draft: draft{ServiceID: "jump", GroupSize: 2, Windows: []Window{{Weekdays: []int{6}, EarliestLocal: "16:00"}}, BudgetMinor: 1000000, BudgetScope: "total"}}
	_, err := h.execute(t.Context(), platform.Actor{}, "any", decision{Action: "draft", Patch: draft{BudgetScope: "unlimited"}}, GuestContext{}, &state, "", "jump")
	if err != nil || tools.created.ThreadID != "jump" || !tools.created.Preferences.BudgetUnlimited || tools.created.Preferences.BudgetTotalMinor != 0 {
		t.Fatal(tools.created, err)
	}
}

func TestExplicitAnyDayAtAnyTime(t *testing.T) {
	for _, text := range []string{"Будем вдвоём, в любой день в любое время.", "В любой день и время"} {
		result := decision{Action: "draft", Patch: draft{GroupSize: 2}}
		result.applyExplicitPreferences(text)
		if !validWindows(result.Patch.Windows) || len(result.Patch.Windows[0].Weekdays) != 7 || result.Patch.GroupSize != 2 {
			t.Fatal(text, result)
		}
	}
	for _, text := range []string{"В любой день в любое время, кроме пятницы", "В любой день после четырёх", "Не в любой день в любое время"} {
		result := decision{Action: "draft"}
		result.applyExplicitPreferences(text)
		if len(result.Patch.Windows) != 0 {
			t.Fatal("lost restrictions", text)
		}
	}
}

func TestActivityChangeNeedsGuestIntent(t *testing.T) {
	for _, tc := range []struct{ text, predicted, want string }{
		{"Хочу батуты, любые бабки", "replace", ""},
		{"Вместо гончарки хочу батуты, без ограничения по цене.", "", "replace"},
		{"Не заменяй гончарку", "replace", ""},
		{"Можно вместо гончарки батуты?", "replace", ""},
		{"Хочу ещё и на батуты", "", "add"},
		{"Вместо субботы ищу батуты", "replace", ""},
	} {
		if got := activityRelation(tc.text, tc.predicted, "Гончарный круг"); got != tc.want {
			t.Errorf("%s: %s", tc.text, got)
		}
	}
}
