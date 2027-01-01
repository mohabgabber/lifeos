package sessions

import (
	dailymodel "lifeos/backend/daily/model"
	dailyrecords "lifeos/backend/daily/records"
	"lifeos/backend/internal/platform"
	"net/http"
	"slices"
	"time"
)

func WellbeingAgenda(s *platform.Server, a platform.AppRequest, r *http.Request) (any, error) {
	var in dailymodel.DayChoice
	if err := platform.Decode(r, &in); err != nil {
		return nil, err
	}
	if in.From < 0 || in.To < 1 || in.From >= in.To || in.To > 24 || in.Buffer < 0 || in.Buffer > 180 || in.Minutes < 0 || in.Minutes > 180 || in.Workout < 0 || in.Workout > 240 || len(in.Apply) > 8 {
		return nil, platform.Bad("Check work hours and durations")
	}
	z, e := dailymodel.WellbeingZone(s, in.Zone)
	if e != nil {
		return nil, e
	}
	day, e := time.ParseInLocation(time.DateOnly, in.Day, z)
	if e != nil || day.Before(time.Now().Add(-26*time.Hour)) || day.After(time.Now().Add(365*24*time.Hour)) {
		return nil, platform.Bad("Choose today or a date in the next year")
	}
	if _, e = a.Tx.ExecContext(a.Ctx, "SELECT pg_advisory_xact_lock(hashtextextended($1,943))", a.ID); e != nil {
		return nil, e
	}
	all, records, e := dailyrecords.WellbeingCalendar(a, append(slices.Clone(dailymodel.ScheduleKinds), "work"), true)
	if e != nil {
		return nil, e
	}
	_, p, e := dailymodel.GetCoach(a)
	if e != nil {
		return nil, e
	}
	choices, issues := dailyrecords.AllocateBlocks(day, time.Now(), in, all, records, p["mode"])
	if len(in.Apply) == 0 {
		return platform.Fields{"choices": choices, "warnings": issues}, nil
	}
	count := 0
	for _, choice := range choices {
		if !slices.Contains(in.Apply, choice.Key) {
			continue
		}
		entry := dailyrecords.DailyRecord{Kind: "block", Title: choice.Title, Start: choice.Start, End: choice.End, Zone: in.Zone, Source: "manual", Category: choice.Category}
		if e = DailyApply(a, dailymodel.DailyAccess{"daily": a}, dailyrecords.DailyChange{Token: "agenda/" + choice.Key, Entry: entry}); e != nil {
			return nil, e
		}
		count++
	}
	if count != len(in.Apply) {
		return nil, platform.Problem{Code: 409, Text: "The calendar changed. Review a fresh preview before adding any blocks."}
	}
	return platform.Fields{"added": count}, nil
}
