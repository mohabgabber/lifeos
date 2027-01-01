package model

import (
	"lifeos/backend/internal/platform"
	"regexp"
	"strings"
)

func ReferenceParent(app, key string) string {
	if app == "learning" || app == "projects" || app == "cinema" {
		id, _, _ := strings.Cut(key, "#")
		return id
	}
	return key
}

// Both readers address unfiltered source lines (articles) or blank-line
// separated paragraphs (lessons), including any non-rendered separators.
var DeskLessonBreak = regexp.MustCompile("\r?\n[ \t]*\r?\n+")

func DeskMatch(hit platform.Fields, body, term string, lesson bool) {
	if term == "" || body == "" {
		return
	}
	if lesson {
		body = strings.TrimSpace(body)
	}
	lower := strings.ToLower(body)
	i := strings.Index(lower, term)
	if i < 0 {
		return
	}
	if lesson {
		hit["position"] = len(DeskLessonBreak.FindAllStringIndex(lower[:i], -1))
	} else {
		hit["position"] = strings.Count(lower[:i], "\n")
	}
	// Unicode case folding may change the UTF-8 byte count. Slice by rune.
	start := len([]rune(lower[:i]))
	runes := []rune(body)
	lo, hi := max(0, start-45), min(len(runes), start+len([]rune(term))+75)
	if hi <= lo {
		return
	}
	snippet := strings.Join(strings.Fields(string(runes[lo:hi])), " ")
	if lo > 0 {
		snippet = "…" + snippet
	}
	if hi < len(runes) {
		snippet += "…"
	}
	hit["snippet"] = snippet
}
