package contact

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

func ValidName(name string) bool {
	size := utf8.RuneCountInString(name)
	return size >= 2 && size <= 80 && strings.IndexFunc(name, unicode.IsLetter) >= 0 &&
		strings.IndexFunc(name, func(r rune) bool {
			return !unicode.IsLetter(r) && !strings.ContainsRune(" -’'", r)
		}) < 0
}

// Phone returns a dialable international number, or an empty string for invalid input.
func Phone(raw string) string {
	raw = strings.TrimSpace(raw)
	var digits strings.Builder
	for i, r := range raw {
		switch {
		case r >= '0' && r <= '9':
			digits.WriteRune(r)
		case i == 0 && r == '+', strings.ContainsRune("() .-", r):
		default:
			return ""
		}
	}
	n := digits.String()
	if strings.HasPrefix(raw, "+") {
		if len(n) >= 10 && len(n) <= 15 && n[0] != '0' {
			return "+" + n
		}
		return ""
	}
	switch {
	case len(n) == 10:
		return "+7" + n
	case len(n) == 11 && (n[0] == '7' || n[0] == '8'):
		return "+7" + n[1:]
	}
	return ""
}
