package agent

import (
	"regexp"
	"strings"

	"freeslot.local/app/internal/contact"
)

var phoneCandidate = regexp.MustCompile(`\+?[0-9(][0-9() .\-]{8,24}[0-9]`)

func localTurn(state *turnState, text string) (decision, bool) {
	switch state.Awaiting {
	case "budget_scope":
		answer := strings.ToLower(strings.Trim(strings.TrimSpace(text), ".!?"))
		switch answer {
		case "на человека", "на одного", "на одного человека", "за человека", "с человека", "за одного", "за одного человека":
			return decision{Action: "draft", Patch: draft{BudgetScope: "per_person"}}, true
		case "за двоих", "на двоих", "за всех", "за группу", "за всю группу", "за всю компанию", "общий бюджет", "за троих", "на троих":
			return decision{Action: "draft", Patch: draft{BudgetScope: "total"}}, true
		default:
			return decision{}, false
		}
	case "guest_name":
		name := strings.TrimSpace(text)
		if strings.HasPrefix(strings.ToLower(name), "меня зовут ") {
			name = strings.TrimSpace(name[len("меня зовут "):])
		}
		name = strings.TrimRight(name, ".!")
		if !contact.ValidName(name) {
			return decision{Action: "reply", Reply: "Напишите, пожалуйста, имя, которым к вам обращаться."}, true
		}
		state.GuestName = name
	case "guest_phone":
		phone := contact.Phone(phoneCandidate.FindString(text))
		if phone == "" {
			return decision{Action: "reply", Reply: "Проверьте номер. Например, +7 900 123-45-67."}, true
		}
		state.GuestPhone = phone
	default:
		return decision{}, false
	}
	return decision{Action: "draft"}, true
}
