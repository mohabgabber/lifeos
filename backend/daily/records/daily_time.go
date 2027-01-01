package records

import (
	cinemamodel "lifeos/backend/cinema/model"
	dailymodel "lifeos/backend/daily/model"
	"lifeos/backend/internal/platform"
	musicmodel "lifeos/backend/music/model"
	projectsmodel "lifeos/backend/projects/model"
	"net/http"
	"time"
)

func SleepFromTimers(mind platform.AppRequest, from, to int64) ([]dailymodel.TimeSegment, error) {
	state, err := projectsmodel.GetFocusForProjects(mind)
	if err != nil {
		return nil, err
	}
	var records []dailymodel.TimeSegment
	for _, v := range state.Segments {
		if !v.Break && v.Activity == "Sleep" && v.End > v.Start && v.End > from && v.Start < to {
			v.Start, v.End = max(from, v.Start), min(to, v.End)
			records = append(records, v)
		}
	}
	return records, nil
}

// On-demand playback evidence. Return timing only, never track titles or IDs.
// No implicit access to a PIN-protected library, even with an old Daily grant.
func DailyMediaSummary(s *platform.Server, a platform.AppRequest, r *http.Request) (any, error) {
	var in struct{ Day, Zone string }
	if err := platform.Decode(r, &in); err != nil {
		return nil, err
	}
	loc, err := time.LoadLocation(in.Zone)
	if err != nil || in.Zone == "" || in.Zone == "Local" {
		return nil, platform.Bad("Check the local time zone")
	}
	start, err := time.ParseInLocation(time.DateOnly, in.Day, loc)
	if err != nil {
		return nil, platform.Bad("Choose a day")
	}
	end := start.AddDate(0, 0, 1)
	intervals := []dailymodel.LimitInterval{}
	expires := a.Until
	viewer, err := cinemamodel.CinemaMember(a.Ctx, a.Tx, r)
	cinemaOK := err == nil && viewer.ID == a.ID && viewer.Enabled && !viewer.Restricted && !viewer.Protected
	if cinemaOK {
		rows, e := a.Tx.QueryContext(a.Ctx, `SELECT t.since_ms,t.until_ms FROM cinema_play_intervals t JOIN cinema_objects o ON o.id=t.object_id WHERE `+cinemamodel.CinemaWhere+` AND t.member=$1 AND t.until_ms>$4 AND t.since_ms<$5`, a.ID, false, viewer.Age, start.UnixMilli(), end.UnixMilli())
		if e != nil {
			return nil, e
		}
		for rows.Next() {
			var l, h int64
			if e = rows.Scan(&l, &h); e != nil {
				rows.Close()
				return nil, e
			}
			intervals = append(intervals, dailymodel.LimitInterval{Start: max(start.UnixMilli(), l), End: min(end.UnixMilli(), h), Group: "video"})
		}
		rows.Close()
		if e = rows.Err(); e != nil {
			return nil, e
		}
	}
	grant, err := s.AppSession(a.Ctx, a.Tx, r, "music")
	musicOK := err == nil && grant.ID == a.ID && !grant.Protected && grant.Check() == nil
	if musicOK {
		settings, e := musicmodel.MusicOptionsOf(platform.AppRequest{Ctx: a.Ctx, Tx: a.Tx, AppSession: grant})
		if e != nil {
			return nil, e
		}
		musicOK = settings.History
		if grant.Until.Before(expires) {
			expires = grant.Until
		}
	}
	if !musicOK && !cinemaOK {
		return platform.Fields{"enabled": false}, nil
	}
	if musicOK {
		rows, err := a.Tx.QueryContext(a.Ctx, `SELECT t.at_time,t.seconds,i.kind FROM music_listens t JOIN lifeos_item i ON i.id=t.item AND i.app='music'
 JOIN members m ON m.id=i.owner AND m.active WHERE t.member=$1 AND (i.owner=$1 OR i.audience='household') AND i.kind IN ('track','episode') AND t.at_time>$2 AND t.at_time<$3 ORDER BY t.at_time`, a.ID, start, end.Add(time.Hour))
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		for rows.Next() {
			var at time.Time
			var seconds float64
			var kind string
			if err = rows.Scan(&at, &seconds, &kind); err != nil {
				return nil, err
			}
			left := max(start.UnixMilli(), at.UnixMilli()-int64(seconds*1000))
			right := min(end.UnixMilli(), at.UnixMilli())
			if right > left {
				intervals = append(intervals, dailymodel.LimitInterval{Start: left, End: right, Group: kind})
			}
		}
		if err = rows.Err(); err != nil {
			return nil, err
		}
	}
	return dailymodel.SummarizePlayback(intervals, expires), nil
}
