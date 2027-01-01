package research

import (
	"strings"
	"unicode"
)

// Map search words back to the original passage, preserving vowel marks,
// punctuation and the complete token in a prefix match. Send plain text runs
// so that Flutter and the browser need not interpret Unicode offsets alike.
func ResearchExcerpt(raw string, matches []researchMatch) (string, []string) {
	text := []rune(raw)
	type word struct {
		start, end int
		key        string
	}
	var words []word
	for i := 0; i < len(text); {
		if !unicode.IsLetter(text[i]) && !unicode.IsNumber(text[i]) {
			i++
			continue
		}
		start := i
		for i < len(text) && (unicode.IsLetter(text[i]) || unicode.IsNumber(text[i]) || unicode.Is(unicode.Mn, text[i])) {
			i++
		}
		for key := range strings.FieldsSeq(ResearchNormalize(string(text[start:i]))) {
			words = append(words, word{start, i, key})
		}
	}
	marked := make([]bool, len(text))
	first := len(text)
	for _, m := range matches {
		if m.exclude {
			continue
		}
		parts := strings.Fields(m.value)
		if len(parts) == 0 {
			continue
		}
		for i := 0; i+len(parts) <= len(words); i++ {
			ok := true
			for j, part := range parts {
				v := words[i+j].key
				if v != part && !(m.prefix && j+1 == len(parts) && strings.HasPrefix(v, part)) {
					ok = false
					break
				}
			}
			if !ok {
				continue
			}
			start, end := words[i].start, words[i+len(parts)-1].end
			first = min(first, start)
			for k := start; k < end; k++ {
				marked[k] = true
			}
		}
	}
	if first == len(text) {
		return ResearchClip(raw, 280), nil
	}
	start := max(0, first-90)
	end := min(len(text), start+280)
	for start > 0 && unicode.Is(unicode.Mn, text[start]) {
		start--
	}
	for end < len(text) && unicode.Is(unicode.Mn, text[end]) {
		end++
	}
	// Even runs are ordinary text, odd runs are highlights.
	runs := []string{}
	from := start
	selected := false
	for i := start; i < end; i++ {
		if marked[i] != selected {
			runs = append(runs, string(text[from:i]))
			from, selected = i, marked[i]
		}
	}
	runs = append(runs, string(text[from:end]))
	if len(runs)%2 == 0 {
		runs = append(runs, "")
	}
	if start > 0 {
		runs[0] = "…" + runs[0]
	}
	if end < len(text) {
		runs[len(runs)-1] += "…"
	}
	return strings.Join(runs, ""), runs
}
