package agent

import (
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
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
		size := utf8.RuneCountInString(name)
		if size < 2 || size > 80 || strings.IndexFunc(name, func(r rune) bool {
			return !unicode.IsLetter(r) && r != ' ' && r != '-' && r != '’' && r != '\''
		}) >= 0 {
			return decision{Action: "reply", Reply: "Напишите, пожалуйста, имя, которым к вам обращаться."}, true
		}
		state.GuestName = name
	case "guest_phone":
		number := phoneCandidate.FindString(text)
		var digits strings.Builder
		for _, r := range number {
			if r >= '0' && r <= '9' {
				digits.WriteRune(r)
			}
		}
		phone := digits.String()
		switch {
		case len(phone) == 10 && !strings.HasPrefix(number, "+"):
			phone = "7" + phone
		case len(phone) == 11 && strings.HasPrefix(phone, "8") && !strings.HasPrefix(number, "+"):
			phone = "7" + phone[1:]
		case len(phone) >= 10 && len(phone) <= 15 && strings.HasPrefix(number, "+") && phone[0] != '0':
		default:
			return decision{Action: "reply", Reply: "Проверьте номер. Например, +7 900 123-45-67."}, true
		}
		state.GuestPhone = "+" + phone
	default:
		return decision{}, false
	}
	return decision{Action: "draft"}, true
}
