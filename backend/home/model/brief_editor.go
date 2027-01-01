package model

import (
	"fmt"
	"regexp"
	"strings"
)

// Keep factual claims, names and units on the server. The model composes
// short, original advice between verbatim statements from the current view.
const BriefEditorialInstruction = `Write a warm English Home briefing. Output plain text. Use each bracketed fact key exactly once as a standalone sentence, never its value. Start with a key. Between or after keys write one or two original, conversational suggestions specific to the topic. Each suggestion must start with an imperative verb such as Try, Keep, Choose, Start, Check, Give, Leave or Take. No assertions, greetings, feelings, dates, times, numbers, names, promises or invented details. Use only simple words and sentence punctuation. Avoid pressure. Example structure only: [progress] [calendar] Try starting with a small step so you can leave a clear place to pick up later.`

type briefDraft struct {
	Facts map[string]string `json:"-"`
	Topic string            `json:"-"`
}

func NewBriefDraft(phase string, completed, focus, window int, shift bool, shown []BriefAction) briefDraft {
	d := briefDraft{map[string]string{}, "rest"}
	if completed > 0 {
		noun := "tasks"
		if completed == 1 {
			noun = "task"
		}
		d.Facts["[progress]"] = fmt.Sprintf("You finished %d %s today.", completed, noun)
	}
	switch {
	case shift:
		d.Topic = "shift"
		d.Facts["[shift]"] = "Your shift comes first."
	case phase == "night":
		d.Facts["[night]"] = "It’s time to wind down."
	case len(shown) > 0 && shown[0].App == "projects" && focus >= 5:
		d.Topic = "first task"
		d.Facts["[focus]"] = fmt.Sprintf("There’s room for a %d-minute block on the first task below.", focus)
		if shown[0].Minutes > window {
			d.Facts["[scope]"] = "The whole task will need more time."
		}
	case len(shown) > 0 && shown[0].Kind == "agenda":
		d.Topic = "calendar"
		d.Facts["[agenda]"] = "Your next commitment is listed below."
	case window >= 10:
		d.Facts["[calendar]"] = fmt.Sprintf("Your calendar has a %d-minute opening now.", window)
		if phase != "evening" {
			d.Topic = "planning"
		}
	default:
		d.Facts["[calendar]"] = "There’s little room on your calendar right now."
	}
	return d
}

var briefSlot = regexp.MustCompile(`\[[a-z]+\][.]?`)

var briefText = regexp.MustCompile(`^[A-Za-z ,.'’-]+$`)

const briefVerbs = " try keep choose start check give leave take pick make set note review pause save look plan open use break begin let write put consider sketch decide focus jot mark step close enjoy ease allow "

func (d briefDraft) Render(raw string) (string, bool) {
	raw = strings.TrimSpace(raw)
	if len(raw) > 800 || !strings.HasPrefix(raw, "[") {
		return "", false
	}
	seen := map[string]bool{}
	invalid := false
	replaced := briefSlot.ReplaceAllStringFunc(raw, func(token string) string {
		token = strings.TrimSuffix(token, ".")
		if seen[token] || d.Facts[token] == "" {
			invalid = true
		}
		seen[token] = true
		return " # "
	})
	if invalid || len(d.Facts) != len(seen) {
		return "", false
	}
	// Only suggestions may be freely phrased. Keep names, measurements,
	// statuses, scheduling claims and unrelated topics out of this channel.
	words := d.Words()
	verbs := briefVerbs
	return d.validateSuggestions(replaced, raw, words, verbs)
}

func (d briefDraft) Words() string {
	verbs := briefVerbs
	words := verbs + " a an the your you yourself to for on with from in into of about before after as by if and or while so that can could would may might want like prefer need feel it its this that these those at up out back away off over through between around under without later now here below then just even small smaller first next last easy simple short quiet quick clear fresh little gentle useful manageable comfortable ready smooth deliberate important loose natural light easier place point pause moment space room breath breathing attention bit few pace transition start end step steps notes thoughts mind details direction idea ideas priority priorities needs matters something thing things move moving taking making giving keeping starting picking looking checking planning leaving thinking getting doing switching finishing deciding helping help ease catch spend stretch settle return wrap ease avoid rushing rush switch remember carry build momentum make count round wind down start stop go let rest relax come finish get again pause do something only when want feels right enough calm slow slowly briefly pick settle begin choose matters most where how what which why "
	switch d.Topic {
	case "first task", "planning":
		words += " task tasks work effort list action goal result progress handoff checkpoint stopping chunk block project "
	case "calendar", "shift":
		words += " calendar commitment shift plan preparation prepare transition agenda "
	}
	return words
}

func (d briefDraft) validateSuggestions(replaced, raw, words, verbs string) (string, bool) {
	count := 0
	for _, section := range strings.Split(replaced, "#") {
		section = strings.TrimSpace(section)
		if section == "" {
			continue
		}
		if !briefText.MatchString(section) || !strings.HasSuffix(section, ".") {
			return "", false
		}
		for _, sentence := range strings.Split(strings.TrimSuffix(section, "."), ".") {
			parts := strings.Fields(strings.ToLower(strings.ReplaceAll(sentence, ",", " ")))
			if len(parts) < 4 || len(parts) > 40 || !strings.Contains(verbs, " "+parts[0]+" ") {
				return "", false
			}
			for _, word := range parts {
				if !strings.Contains(words, " "+word+" ") {
					return "", false
				}
			}
			count++
		}
	}
	if count == 0 || count > 2 {
		return "", false
	}
	return strings.Join(strings.Fields(briefSlot.ReplaceAllStringFunc(raw, func(token string) string {
		return " " + d.Facts[strings.TrimSuffix(token, ".")] + " "
	})), " "), true
}
