package model

import (
	"lifeos/backend/internal/platform"
	"regexp"
	"strings"
)

var DailyKinds = strings.Fields("preferences event task appointment shift medication block work timeline routine routine-run completion profile rule focus-log override place usage browser activity sleep measurement nutrition grocery plan preset coffee reflection meditation thought soundscape budget classification suggestion photo recipe training")

var DailyBrowserHost = regexp.MustCompile(`^[a-z0-9_-][a-z0-9._-]*\.[a-z0-9_-]+\.?$`)

var DailyKey = regexp.MustCompile("^[a-zA-Z0-9._:/+-]{8,220}$")

func DailyScope(kind string) string {
	switch kind {
	case "sleep", "activity", "measurement", "nutrition", "photo", "recipe", "training", "coffee", "medication":
		return "health"
	case "reflection", "meditation", "thought", "soundscape", "profile", "rule", "focus-log":
		return "mind"
	}
	return "daily"
}

// A custom switch can only narrow an existing approval. Omitted switches
// preserve choices made before the individual controls were introduced.
var DailyControlKeys = strings.Fields("routineTime routineWake routineWork routineAfter focusTime focusWork focusAfter focusStep focusComplete goalReview linksReview appReview quiet")

func DailyStartControl(trigger string, focus bool) string {
	if focus {
		switch trigger {
		case "Scheduled":
			return "focusTime"
		case "Work":
			return "focusWork"
		case "After work":
			return "focusAfter"
		case "Routine":
			return "focusStep"
		case "Completion":
			return "focusComplete"
		}
	} else {
		switch trigger {
		case "Scheduled":
			return "routineTime"
		case "Wake":
			return "routineWake"
		case "Work":
			return "routineWork"
		case "After work":
			return "routineAfter"
		}
	}
	return ""
}

type DailyAccess map[string]platform.AppRequest
