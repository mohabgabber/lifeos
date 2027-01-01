package model

import (
	"fmt"
	projectsmodel "lifeos/backend/projects/model"
)

// The editor can compose a fact and a suggestion independently. It only
// receives the time window, counts and action types, never private titles.
func BriefAdvice(phase string, shown []BriefAction, focus, window int, shift bool) map[string]string {
	if shift || len(shown) == 0 {
		return nil
	}
	x := shown[0]
	switch {
	case phase == "night" && x.Kind == "agenda":
		return map[string]string{"1": "Check the time below before you put your phone away.", "2": "A quick look at your next commitment is enough for tonight."}
	case phase == "night":
		return nil
	case x.App == "projects" && x.Minutes > window && focus >= 5:
		return map[string]string{"1": fmt.Sprintf("There isn’t room for the whole task. Spend %d minutes on its first step and leave yourself a short handoff.", focus), "2": fmt.Sprintf("Start with a %d-minute pass. The remaining work will need another slot.", focus)}
	case x.App == "projects" && focus >= 5:
		return map[string]string{"1": fmt.Sprintf("Try a %d-minute block on the first task below. There’s space for it before the next calendar boundary.", focus), "2": fmt.Sprintf("Set aside %d minutes for that first task while there’s room on your calendar.", focus)}
	case x.App == "music" || x.App == "cinema":
		return map[string]string{"1": "If you’d like a break, there’s time to finish the pick below.", "2": "Your next break could fit the suggestion below, with no need to rush."}
	case x.Kind == "agenda" && x.Score >= 35:
		return map[string]string{"1": "Check the details of your commitment before picking up another task.", "2": "Keep the next few minutes clear for the calendar item below."}
	case phase == "evening" && x.App == "projects":
		return map[string]string{"1": "Check the deadline below before closing out the day.", "2": "Give the remaining deadline one last look this evening."}
	}
	return nil
}

func BriefingPeriod(hour int) string {
	switch {
	case hour < 5 || hour >= 22:
		return "night"
	case hour < 12:
		return "morning"
	case hour < 18:
		return "afternoon"
	default:
		return "evening"
	}
}

func BriefRelevant(t projectsmodel.ProjectTask, day, phase string) bool {
	if phase == "night" || t.Stage == "Done" || t.Stage == "Blocked" || t.Start > day {
		return false
	}
	due := t.Due != "" && t.Due <= day
	if phase == "evening" {
		return due && (t.Priority == "Urgent" || t.Priority == "High")
	}
	return due || t.Start == day || t.Stage == "Doing"
}

func BriefingLead(phase string, done, window int, known bool) string {
	progress := ""
	if done == 1 {
		progress = "You finished one task today. "
	} else if done > 1 {
		progress = fmt.Sprintf("You finished %d tasks today. ", done)
	}
	switch phase {
	case "night":
		return progress + "Time to wind down. The rest can wait until morning."
	case "evening":
		return progress + "Here's your evening at a glance."
	case "morning":
		progress = "Here's how your morning looks. "
	case "afternoon":
		if done == 0 {
			progress = "Here's what's ahead this afternoon. "
		}
	}
	if !known {
		return progress + "Your calendar is unavailable right now."
	}
	if window >= 10 {
		return progress + fmt.Sprintf("Your calendar has a %d-minute gap now.", window)
	}
	return progress + "Your calendar is busy right now."
}

func BriefVoices(phase, lead string, done, window int, known bool) map[string]string {
	alt := ""
	if done > 0 {
		alt = fmt.Sprintf("You've checked off %d tasks today. ", done)
		if done == 1 {
			alt = "You've checked off one task today. "
		}
	}
	switch phase {
	case "night":
		alt += "Keep the rest of the night quiet if you can."
	case "evening":
		alt += "Here’s what’s left for this evening."
	default:
		if !known {
			alt += "I couldn’t check your calendar. Open Daily for your latest plans."
		} else if window < 10 {
			alt += "There’s little room on your calendar right now. Save longer work for a clearer stretch."
		} else {
			alt += fmt.Sprintf("You have a %d-minute opening on your calendar. Pick one thing that fits.", window)
		}
	}
	return map[string]string{"A": lead, "B": alt}
}
