package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"
	_ "time/tzdata"

	"freeslot.local/app/internal/booking/inventory"
	"freeslot.local/app/internal/platform"
)

type draft struct {
	ServiceID   string     `json:"service_id"`
	GroupSize   int        `json:"group_size"`
	Windows     windowList `json:"windows"`
	BudgetMinor int64      `json:"budget_minor"`
	BudgetScope string     `json:"budget_scope"`
}

type windowList []Window

func (list *windowList) UnmarshalJSON(raw []byte) error {
	if len(raw) != 0 && raw[0] == '{' {
		var single Window
		if err := json.Unmarshal(raw, &single); err != nil {
			return err
		}
		*list = windowList{single}
		return nil
	}
	return json.Unmarshal(raw, (*[]Window)(list))
}

type turnState struct {
	Pending        *draft           `json:"pending_service,omitempty"`
	PendingMessage string           `json:"pending_message,omitempty"`
	GuestName      string           `json:"guest_name,omitempty"`
	GuestPhone     string           `json:"guest_phone,omitempty"`
	Draft          draft            `json:"draft"`
	RequestID      string           `json:"request_id,omitempty"`
	RequestVersion int              `json:"request_version,omitempty"`
	Awaiting       string           `json:"awaiting,omitempty"`
	Offer          *inventory.Quote `json:"offer,omitempty"`
	Options        []Option         `json:"options,omitempty"`
}

// Booking omits requests that have already led to a hold or a confirmation.
// Only an unfinished draft or an editable request can supply the next draft's preferences.
func (s turnState) editableDraft(requests []WaitRequest) turnState {
	for _, req := range requests {
		if req.RequestID == s.RequestID && (s.RequestVersion == req.Version || req.Version == 0) {
			return s
		}
		if req.RequestID == s.RequestID || len(requests) == 1 {
			p := req.Preferences
			return turnState{GuestName: s.GuestName, GuestPhone: s.GuestPhone, RequestID: req.RequestID, RequestVersion: req.Version, Offer: s.Offer, Options: s.Options, Draft: draft{
				ServiceID: p.ServiceID, GroupSize: p.GroupSize, BudgetMinor: p.BudgetTotalMinor, BudgetScope: budgetScope(p), Windows: p.Windows,
			}}
		}
	}
	if s.RequestID == "" {
		return s
	}
	return turnState{GuestName: s.GuestName, GuestPhone: s.GuestPhone}
}

func budgetScope(p Preferences) string {
	if p.BudgetUnlimited {
		return "unlimited"
	}
	if p.BudgetTotalMinor == 0 {
		return "free"
	}
	return "total"
}

type decision struct {
	Relation         string `json:"relation,omitempty"`
	Action           string `json:"action"`
	Reply            string `json:"reply"`
	Patch            draft  `json:"patch"`
	Window           Window `json:"window"`
	BudgetTotalMinor int64  `json:"budget_total_minor"`
	Option           int    `json:"option"`
	OfferID          string `json:"offer_id"`
	SearchTime       string `json:"search_time"`
	AnyTime          bool   `json:"any_time"`
	KeepOriginalTime bool   `json:"keep_original_time"`
}

func validWindows(windows []Window) bool {
	if len(windows) == 0 || len(windows) > 14 {
		return false
	}
	for _, window := range windows {
		if window.LocalDate != "" {
			day, err := time.Parse(time.DateOnly, window.LocalDate)
			if err != nil || len(window.Weekdays) != 1 || window.Weekdays[0] != (int(day.Weekday())+6)%7+1 {
				return false
			}
		}
		if len(window.Weekdays) == 0 || len(window.Weekdays) > 7 {
			return false
		}
		if _, err := time.Parse("15:04", window.EarliestLocal); err != nil {
			return false
		}
		for _, day := range window.Weekdays {
			if day < 1 || day > 7 {
				return false
			}
		}
	}
	return true
}

func validPendingWindows(windows []Window) bool {
	if len(windows) == 0 {
		return false
	}
	withTime := append([]Window(nil), windows...)
	for i := range withTime {
		if withTime[i].EarliestLocal == "" {
			withTime[i].EarliestLocal = "00:00"
		}
	}
	return validWindows(withTime)
}

func draftQuestion(d draft) (string, string) {
	switch {
	case d.ServiceID == "":
		return "service_id", "Какое занятие вас интересует?"
	case d.GroupSize == 0:
		return "group_size", "Сколько будет гостей?"
	case !validWindows(d.Windows):
		if validPendingWindows(d.Windows) {
			return "windows", "С какого времени вам удобно прийти? Если время любое, так и напишите."
		}
		return "windows", "Какие дни и время вам подходят?"
	case d.BudgetMinor == 0 && d.BudgetScope != "unlimited" && d.BudgetScope != "free":
		return "budget_minor", "На какой бюджет рассчитываете?"
	case d.BudgetScope == "":
		return "budget_scope", "Это бюджет за всю компанию или на одного человека?"
	default:
		return "", ""
	}
}

func activeQuote(offers []inventory.Quote, id string) *inventory.Quote {
	for _, offer := range offers {
		if id == "" || id == offer.OfferID {
			return &offer
		}
	}
	return nil
}

func (h chat) execute(ctx context.Context, a platform.Actor, id string, result decision, guest GuestContext,
	state *turnState, bookingID, threadID string) (Msg, error) {
	reply := Msg{MessageID: "agent:" + id, Kind: "text", Role: "agent"}
	switch result.Action {
	case "draft":
		patch := result.Patch
		for i := range patch.Windows {
			if patch.Windows[i].EarliestLocal == "00:00" && !result.AnyTime {
				patch.Windows[i].EarliestLocal = ""
			}
		}
		if patch.ServiceID != "" {
			for _, service := range guest.Services {
				if service.ServiceID == patch.ServiceID {
					state.Draft.ServiceID = patch.ServiceID
					break
				}
			}
		}
		if patch.GroupSize > 0 && patch.GroupSize <= 100 {
			state.Draft.GroupSize = patch.GroupSize
		}
		if validWindows(patch.Windows) || validPendingWindows(patch.Windows) {
			state.Draft.Windows = patch.Windows
		}
		if patch.BudgetMinor > 0 && patch.BudgetMinor <= 1_000_000_000 {
			if patch.BudgetMinor != state.Draft.BudgetMinor {
				state.Draft.BudgetScope = ""
			}
			state.Draft.BudgetMinor = patch.BudgetMinor
		}
		if patch.BudgetScope == "unlimited" || patch.BudgetScope == "free" {
			state.Draft.BudgetScope = patch.BudgetScope
			state.Draft.BudgetMinor = 0
		}
		if patch.BudgetScope == "total" || patch.BudgetScope == "per_person" {
			state.Draft.BudgetScope = patch.BudgetScope
		}
		if state.Draft.GroupSize == 1 && state.Draft.BudgetMinor > 0 && state.Draft.BudgetScope == "" {
			state.Draft.BudgetScope = "total"
		}
		state.Awaiting, reply.Text = draftQuestion(state.Draft)
		if state.Awaiting != "" {
			if state.Awaiting == "service_id" && len(guest.Services) > 0 {
				var names []string
				for _, service := range guest.Services {
					names = append(names, service.Name)
				}
				reply.Text += " В студии есть " + strings.Join(names, ", ") + "."
			}
			return reply, nil
		}
		d := state.Draft
		total := d.BudgetMinor
		if d.BudgetScope == "per_person" {
			total *= int64(d.GroupSize)
		}
		p := Preferences{BudgetUnlimited: d.BudgetScope == "unlimited", ServiceID: d.ServiceID, GroupSize: d.GroupSize, BudgetTotalMinor: total, Windows: d.Windows}
		if state.RequestID == "" {
			switch {
			case state.GuestName == "":
				state.Awaiting = "guest_name"
				reply.Text = "Как к вам обращаться?"
				return reply, nil
			case state.GuestPhone == "":
				state.Awaiting = "guest_phone"
				reply.Text = "Укажите номер телефона для связи по заявке."
				return reply, nil
			}
			req, err := h.tools.CreateWaitRequest(ctx, a, CreateWaitRequest{
				CommandID: id, ThreadID: threadID, Preferences: p,
				GuestName: state.GuestName, GuestPhone: state.GuestPhone,
			})
			if err != nil {
				return reply, err
			}
			state.RequestID, state.RequestVersion = req.RequestID, req.Version
			reply.Text = "Заявка в листе ожидания. Когда освободятся подходящие места, предложение появится здесь."
			if !guest.AcceptsDeposits {
				reply.Text += " Пока студия предлагает только занятия без предоплаты."
			}
			return reply, nil
		}
		for _, current := range guest.Requests {
			if current.RequestID != state.RequestID {
				continue
			}
			updated, err := h.tools.UpdateWaitRequest(ctx, a, current.RequestID, UpdateWaitRequest{
				CommandID: id, ExpectedVersion: current.Version, Preferences: p,
			})
			if err == nil {
				state.RequestVersion = updated.Version
			}
			reply.Text = "Обновили условия заявки в листе ожидания."
			return reply, err
		}
		reply.Text = "Эту заявку больше нельзя изменить через чат."
	case "search":
		quote := activeQuote(guest.Offers, "")
		if quote == nil || len(guest.Offers) != 1 {
			reply.Text = "Для поиска альтернативы нужно одно действующее предложение."
			break
		}
		window := result.Window
		window.EarliestLocal = ""
		if result.SearchTime != "" {
			if result.SearchTime != "00:00" || result.AnyTime {
				window.EarliestLocal = result.SearchTime
			}
		} else if result.KeepOriginalTime {
			for i, original := range state.Draft.Windows {
				if i > 0 && window.EarliestLocal != original.EarliestLocal {
					reply.Text = "Какое из указанных в заявке ограничений по времени сохранить?"
					return reply, nil
				}
				window.EarliestLocal = original.EarliestLocal
			}
		}
		if !validWindows([]Window{window}) {
			reply.Text = "На какой день и с какого времени поискать? Если время любое, так и напишите."
			break
		}
		options, err := h.tools.SearchAlternatives(ctx, a, SearchAlternatives{
			OfferID: quote.OfferID, GroupSize: quote.Seats, Window: window,
		})
		if isUnavailableChoice(err) {
			state.Offer, state.Options = nil, nil
			reply.Text = "Исходное предложение уже недоступно. Проверьте актуальные предложения в чате."
			break
		}
		if err != nil {
			return reply, err
		}
		state.Offer, state.Options = quote, nil
		limit := result.BudgetTotalMinor
		limited := limit > 0
		if !limited && result.Patch.BudgetScope != "unlimited" {
			for _, request := range guest.Requests {
				if request.RequestID == state.RequestID {
					limit = request.Preferences.BudgetTotalMinor
					limited = !request.Preferences.BudgetUnlimited
					break
				}
			}
		}
		for _, option := range options {
			if !limited || option.TotalMinor <= limit {
				state.Options = append(state.Options, option)
			}
			if len(state.Options) == 3 {
				break
			}
		}
		reply.Text = "Подходящих альтернатив пока нет. Первоначальное предложение действует до своего срока."
		if len(state.Options) == 0 && len(options) != 0 {
			reply.Text = "Найденные варианты дороже вашего бюджета. Первоначальное предложение действует до своего срока."
		}
		if len(state.Options) > 0 {
			reply.Text = "Нашлись варианты. Первоначальное предложение действует до своего срока:"
			for i, option := range state.Options {
				when := option.StartsAt
				if instant, err := time.Parse(time.RFC3339, when); err == nil {
					if loc, err := time.LoadLocation(guest.Timezone); err == nil {
						when = instant.In(loc).Format("02.01 в 15:04")
					}
				}
				reply.Text += fmt.Sprintf("\n%d. %s, мест: %d. За группу %d,%02d ₽, из них предоплата %d,%02d ₽.", i+1, when, option.Seats,
					option.TotalMinor/100, option.TotalMinor%100, option.DepositMinor/100, option.DepositMinor%100)
			}
			reply.Text += "\nНапишите номер варианта, если хотите выбрать его."
		}
	case "switch":
		if state.Offer == nil || result.Option < 1 || result.Option > len(state.Options) {
			reply.Text = "Сначала уточните, на какой день поискать альтернативу."
			break
		}
		quote := activeQuote(guest.Offers, state.Offer.OfferID)
		if quote == nil || quote.Version != state.Offer.Version {
			reply.Text = "Исходное предложение изменилось или истекло. Запросите актуальные варианты."
			break
		}
		_, err := h.tools.SwitchOffer(ctx, a, SwitchOffer{CommandID: id, OfferID: quote.OfferID,
			ExpectedVersion: quote.Version, ChosenOption: state.Options[result.Option-1]})
		if isUnavailableChoice(err) {
			state.Offer, state.Options = nil, nil
			reply.Text = "Выбранный вариант уже недоступен на показанных условиях. Можно повторить поиск или выбрать действующее предложение в чате."
			break
		}
		if err != nil {
			return reply, err
		}
		state.Offer, state.Options = nil, nil
		reply.Text = "Студия подтвердила доступность выбранного занятия. Новое предложение появится в чате."
	case "leave":
		var err error
		if threadID != "" {
			err = h.tools.LeaveRequest(ctx, a, threadID, id)
		} else {
			err = h.tools.LeaveWaitlist(ctx, a, id)
		}
		if err != nil {
			return reply, err
		}
		*state = turnState{}
		reply.Text = "Заявка снята с подбора. Оформленные брони сохраняются."
	case "decline":
		offer := activeQuote(guest.Offers, result.OfferID)
		if offer == nil || result.OfferID == "" {
			reply.Text = "Уточните, от какого действующего предложения вы хотите отказаться."
			break
		}
		if err := h.tools.DeclineOffer(ctx, a, offer.OfferID, id, offer.Version); err != nil {
			var failure *BookingError
			if errors.As(err, &failure) && (failure.Status == http.StatusNotFound || failure.Status == http.StatusConflict) {
				reply.Text = "Это предложение уже изменилось или истекло."
				break
			}
			return reply, err
		}
		if state.Offer != nil && state.Offer.OfferID == offer.OfferID {
			state.Offer, state.Options = nil, nil
		}
		reply.Text = "Отклонили предложенную дату. Ваша заявка остаётся в листе ожидания."
	case "payment":
		if bookingID == "" {
			reply.Text = "В чате ещё нет брони со счётом."
			break
		}
		invoice, err := h.tools.CheckDepositInvoice(ctx, a, bookingID)
		if err != nil {
			var failure *BookingError
			if errors.As(err, &failure) && (failure.Status == http.StatusNotFound || failure.Status == http.StatusNotImplemented) {
				reply.BookingID = bookingID
				reply.Text = "Для этой брони нет доступного счёта. Статус брони показан в карточке."
				break
			}
			return reply, err
		}
		reply.BookingID = bookingID
		switch invoice.State {
		case "PAID":
			reply.Text = "Оплата подтверждена."
		case "PENDING":
			reply.Text = "Счёт ожидает оплаты."
		case "CANCELED":
			reply.Text = "Счёт отменён."
		default:
			reply.Text = "Проверяем оплату."
		}
	default:
		reply.Text = strings.TrimSpace(result.Reply)
		if reply.Text == "" {
			reply.Text = "Расскажите, на какое занятие вы хотите попасть."
		}
	}
	return reply, nil
}

func isUnavailableChoice(err error) bool {
	var failure *BookingError
	return errors.As(err, &failure) && (failure.Status == http.StatusNotFound || failure.Code == "stale_version" || failure.Code == "places_unavailable" || failure.Code == "offer_expired" || failure.Code == "payment_unavailable")
}
