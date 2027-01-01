package sessions

import (
	dailyrecords "lifeos/backend/daily/records"
	"lifeos/backend/internal/platform"
	"time"
)

func focusAfterCompletion(a platform.AppRequest, id, revision string, due, now time.Time) error {
	enabled, e := dailyrecords.CanScheduleFocus(a, "Completion")
	if e != nil || !enabled {
		return e
	}
	for _, kind := range []string{"profile", "rule"} {
		if err := dailyrecords.EachDaily(a, kind, func(row platform.AppItem, v dailyrecords.DailyRecord) error {
			if v.ApprovedFocus() && v.Options["focusWhen"] == "Completion" && v.Options["focusRoutine"] == id && v.Options["routineVersion"] == revision {
				return beginScheduledFocus(a, row, v, due, now)
			}
			return nil
		}); err != nil {
			return err
		}
	}
	return nil
}
