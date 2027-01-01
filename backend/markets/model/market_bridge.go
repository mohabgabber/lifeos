package model

import (
	"strings"
	"unicode"
)

func MarketMention(l Listing, title string) bool {
	if len(l.Name) > 3 && strings.Contains(strings.ToLower(title), strings.ToLower(l.Name)) {
		return true
	}
	for _, w := range strings.FieldsFunc(title, func(c rune) bool { return !unicode.IsDigit(c) && !unicode.IsLetter(c) && c != '.' }) {
		if len(w) >= 2 && strings.EqualFold(strings.Trim(w, "."), l.Ticker) {
			return true
		}
	}
	return false
}
