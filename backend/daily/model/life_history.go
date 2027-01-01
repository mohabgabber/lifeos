package model

import (
	"lifeos/backend/internal/platform"
)

// Build retrospectives only in the caller's transaction. The values themselves
// are never persisted, so hiding an app, deleting a record or enabling a PIN
// immediately removes it from future views, including old years.
type historyMetric struct {
	Key, Source, Label, Unit string `json:"-"`
}

var HistoryCatalog = []historyMetric{
	{"focus", "daily", "Focused time", "min"},
	{"clock-work", "daily", "Work clock", "min"},
	{"clock-learning", "daily", "Learning clock", "min"},
	{"clock-exercise", "daily", "Exercise clock", "min"},
	{"clock-travel", "daily", "Travel clock", "min"},
	{"clock-other", "daily", "Other timed activities", "min"},
	{"clock-break", "daily", "Timed breaks", "min"},
	{"done", "daily", "Tasks finished", ""},
	{"events", "daily", "Calendar entries", ""},
	{"xp", "daily", "Daily progress", "XP"},
	{"steps", "health", "Steps", ""},
	{"sleep", "health", "Sleep", "h"},
	{"meals", "health", "Meals recorded", ""},
	{"workouts", "health", "Workouts", ""},
	{"walking", "health", "Walking (includes estimates)", "km"},
	{"mood", "health", "Mood check-ins", ""},
	{"music", "music", "Listening time", "min"},
	{"podcast", "music", "Podcasts within listening time", "min"},
	{"cinema", "cinema", "Videos last watched", ""},
	{"study", "learning", "Active study", "min"},
	{"reading", "learning", "Reading time", "min"},
	{"reviews", "learning", "Card reviews", ""},
	{"recall", "learning", "Successful recalls", ""},
	{"academy", "learning", "Academy progress", "XP"},
	{"games", "hobbies", "Game sessions", ""},
	{"projects", "projects", "Project tasks finished", ""},
	{"milestones", "projects", "Project milestones", ""},
	{"expenses", "finance", "Expenses logged", ""},
	{"travel", "routes", "Travel recorded", "km"},
	{"routes", "routes", "Route days", ""},
	{"memories", "daily", "Saved memories", ""},
}

// Walk the encrypted source in order without imposing the dashboard's recent
// record cap. All callers must pass a currently available, authorized source.
func LifeHistoryItems(a platform.AppRequest, kinds []string, visit func(platform.AppItem) error) error {
	rows, e := a.Tx.QueryContext(a.Ctx, platform.AppItemQuery+" AND i.owner=$2 AND i.kind=ANY($3::text[]) AND (i.audience='private' OR i.app='daily' AND i.kind='event' AND i.audience='household') ORDER BY i.id", a.App, a.ID, kinds)
	if e != nil {
		return e
	}
	defer rows.Close()
	for rows.Next() {
		item, err := a.ReadItem(rows)
		if err != nil {
			return err
		}
		if err = visit(item); err != nil {
			return err
		}
	}
	return rows.Err()
}
