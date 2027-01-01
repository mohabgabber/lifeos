package daily

import (
	"database/sql"
	"encoding/json"
	"errors"
	dailyrecords "lifeos/backend/daily/records"
	dailysessions "lifeos/backend/daily/sessions"
	"lifeos/backend/internal/platform"
	"time"
)

func routineCommand(a platform.AppRequest, in DailyInput, now time.Time) error {
	x, e := a.Get(in.ID, true)
	if errors.Is(e, sql.ErrNoRows) {
		return platform.Missing
	}
	if e != nil {
		return e
	}
	if x.Kind != "routine" || !x.Owned {
		return platform.Missing
	}
	if in.Command == "start" {
		if x.Version != in.PlanVersion {
			return platform.Problem{Code: 409, Text: "This routine changed. Refresh it first."}
		}
		var plan dailyrecords.DailyRecord
		if e = json.Unmarshal(x.Data, &plan); e != nil {
			return e
		}
		return dailysessions.StartRun(a, x, plan, now, now, "manual", in.Version)
	}
	slot, e := a.Personal("routine-run", x.ID)
	if e != nil {
		return e
	}
	if slot.Version == 0 || slot.Version != in.Version {
		return platform.Problem{Code: 409, Text: "Routine changed on another device. Refresh it first."}
	}
	var v dailyrecords.DailyRecord
	if e = json.Unmarshal(slot.Data, &v); e != nil {
		return e
	}
	if v.Run == nil || v.Done {
		return platform.Problem{Code: 409, Text: "This routine has ended"}
	}
	if in.Command == "tick" {
		changed, err := dailysessions.TickRun(a, &v, now)
		if err != nil || !changed {
			return err
		}
		return dailysessions.SaveRun(a, slot, v, now, false)
	}
	if e = v.Step(in.Command, now.UnixMilli()); e != nil {
		return e
	}
	return dailysessions.SaveRun(a, slot, v, now, in.Command == "cancel")
}
